package todo

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

type MarkdownFile struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

const notePreamble = "<!-- simpletodo-note-v1:"

func markdownDocument(f MarkdownFile) (NoteDocument, error) {
	var doc NoteDocument
	if !strings.EqualFold(filepath.Ext(f.Name), ".md") || !utf8.ValidString(f.Content) || strings.ContainsRune(f.Content, 0) {
		return doc, fail("VALIDATION_ERROR", "仅支持 UTF-8 的 Markdown 文件")
	}
	doc.Content = strings.TrimPrefix(f.Content, "\ufeff")
	doc.Title = strings.TrimSuffix(filepath.Base(f.Name), filepath.Ext(f.Name))
	if line, body, ok := strings.Cut(doc.Content, "\n"); ok && strings.HasPrefix(line, notePreamble) {
		data, err := base64.StdEncoding.DecodeString(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(line), notePreamble), " -->"))
		var meta struct {
			Title     string
			CreatedAt int64
		}
		if err == nil && json.Unmarshal(data, &meta) == nil && strings.TrimSpace(meta.Title) != "" {
			doc.Content, doc.Title, doc.CreatedAt = body, meta.Title, meta.CreatedAt
		}
	} else if title, _, _ := strings.Cut(doc.Content, "\n"); strings.HasPrefix(title, "# ") {
		doc.Title = strings.TrimSpace(title[2:])
	}
	return doc, validateNote(doc, false)
}

func markdownFile(n Note) MarkdownFile {
	data, _ := json.Marshal(struct {
		Title     string
		CreatedAt int64
	}{n.Title, n.CreatedAt})
	safe := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, n.Title)
	safe = strings.Trim(safe, ". ")
	if safe == "" {
		safe = "笔记"
	}
	safe = string([]rune(safe)[:min(52, utf8.RuneCountInString(safe))])
	switch strings.ToUpper(strings.Split(safe, ".")[0]) {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		safe = "_" + safe
	}
	return MarkdownFile{safe + ".md", notePreamble + base64.StdEncoding.EncodeToString(data) + " -->\n" + n.Content}
}

func (e *Engine) ImportMarkdown(files []MarkdownFile) (int, error) {
	if len(files) > 500 {
		return 0, fail("VALIDATION_ERROR", "每次最多导入 500 篇笔记")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	for _, file := range files {
		doc, er := markdownDocument(file)
		if er != nil {
			return 0, fmt.Errorf("%s · %w", file.Name, er)
		}
		if _, er = persistNote(tx, doc, e.now().UnixMilli(), true); er != nil {
			return 0, er
		}
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	e.signal()
	return len(files), nil
}

// Only the native service can supply paths, via the platform file picker.
func (e *Engine) ImportMarkdownPaths(paths []string) (int, error) {
	if len(paths) > 500 {
		return 0, fail("VALIDATION_ERROR", "每次最多导入 500 篇笔记")
	}
	files := make([]MarkdownFile, 0, len(paths))
	remaining := 32 * 1024 * 1024
	for _, p := range paths {
		file, err := os.Open(p)
		if err != nil {
			return 0, err
		}
		data, err := io.ReadAll(io.LimitReader(file, 1010000))
		file.Close()
		if err != nil {
			return 0, err
		}
		remaining -= len(data)
		if remaining < 0 || len(data) >= 1010000 {
			return 0, fail("VALIDATION_ERROR", "单篇正文最多 1 MB，批量最多 32 MiB")
		}
		files = append(files, MarkdownFile{filepath.Base(p), string(data)})
	}
	return e.ImportMarkdown(files)
}

func (e *Engine) ExportMarkdown(ids []string) ([]MarkdownFile, error) {
	if len(ids) == 0 || len(ids) > 500 {
		return nil, fail("VALIDATION_ERROR", "请选择 1—500 篇笔记")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	files := make([]MarkdownFile, 0, len(ids))
	remaining := 32 * 1024 * 1024
	used := map[string]bool{}
	for _, id := range ids {
		var n Note
		if err := e.db.QueryRow("SELECT title,content,created_at FROM notes WHERE id=?", id).Scan(&n.Title, &n.Content, &n.CreatedAt); err != nil {
			return nil, err
		}
		f := markdownFile(n)
		remaining -= len(f.Content)
		if remaining < 0 {
			return nil, fail("VALIDATION_ERROR", "批量最多 32 MiB，请分批导出")
		}
		stem := strings.TrimSuffix(f.Name, ".md")
		for i := 2; used[strings.ToLower(f.Name)]; i++ {
			f.Name = fmt.Sprintf("%s (%d).md", stem, i)
		}
		used[strings.ToLower(f.Name)] = true
		files = append(files, f)
	}
	return files, nil
}

func (e *Engine) ExportMarkdownDirectory(ids []string, dir string) (int, error) {
	files, err := e.ExportMarkdown(ids)
	if err != nil {
		return 0, err
	}
	for i, f := range files {
		name := f.Name
		for n := 2; ; n++ {
			path := filepath.Join(dir, name)
			file, er := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if os.IsExist(er) {
				name = fmt.Sprintf("%s (%d).md", strings.TrimSuffix(f.Name, ".md"), n)
				continue
			}
			if er != nil {
				return i, er
			}
			_, er = file.WriteString(f.Content)
			if closeErr := file.Close(); er == nil {
				er = closeErr
			}
			if er != nil {
				_ = os.Remove(path)
				return i, er
			}
			break
		}
	}
	return len(files), nil
}
