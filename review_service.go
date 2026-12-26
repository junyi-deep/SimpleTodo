package main

import (
	"changeme/internal/todo"
)

func (s *TodoService) OpenReviewNote(id string) error {
	if err := s.ready(); err != nil {
		return err
	}
	if _, err := s.core().ReadNote(id); err != nil {
		return err
	}
	s.mu.Lock()
	s.pendingReviewNote = id
	s.mu.Unlock()
	if err := s.ShowWindow("review"); err != nil {
		return err
	}
	s.app.Event.Emit("todo:open-note")
	return nil
}
func (s *TodoService) TakeReviewNote() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.pendingReviewNote
	s.pendingReviewNote = ""
	return id
}
func (s *TodoService) ImportNoteFiles() (int, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	paths, err := s.app.Dialog.OpenFile().SetTitle("导入 Markdown 笔记").AddFilter("Markdown", "*.md").PromptForMultipleSelection()
	if err != nil || len(paths) == 0 {
		return 0, err
	}
	return s.core().ImportMarkdownPaths(paths)
}
func (s *TodoService) ExportNoteFiles(ids []string) (int, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	dir, err := s.app.Dialog.OpenFile().SetTitle("选择笔记导出目录").CanChooseFiles(false).CanChooseDirectories(true).PromptForSingleSelection()
	if err != nil || dir == "" {
		return 0, err
	}
	return s.core().ExportMarkdownDirectory(ids, dir)
}
func (s *TodoService) ReviewReport(q todo.ReviewQuery) (todo.ReviewResult, error) {
	if err := s.ready(); err != nil {
		return todo.ReviewResult{}, err
	}
	return s.core().ReviewReport(q)
}
func (s *TodoService) ReviewDraft(q todo.ReviewQuery) (todo.Note, error) {
	if err := s.ready(); err != nil {
		return todo.Note{}, err
	}
	return s.core().ReviewDraft(q)
}
func (s *TodoService) ReadNote(id string) (todo.NoteDocument, error) {
	if err := s.ready(); err != nil {
		return todo.NoteDocument{}, err
	}
	return s.core().ReadNote(id)
}
func (s *TodoService) RelatedNotes(logicalID string) (todo.NotePage, error) {
	if err := s.ready(); err != nil {
		return todo.NotePage{}, err
	}
	return s.core().RelatedNotes(logicalID)
}
func (s *TodoService) NoteList(q todo.NoteSearch) (todo.NotePage, error) {
	if err := s.ready(); err != nil {
		return todo.NotePage{}, err
	}
	return s.core().NoteList(q)
}
func (s *TodoService) SaveDocument(doc todo.NoteDocument, key string) (todo.NoteDocument, error) {
	if err := s.ready(); err != nil {
		return todo.NoteDocument{}, err
	}
	return s.core().SaveDocument(doc, key)
}
func (s *TodoService) KeepNoteDraft(key string, doc todo.NoteDocument) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core().KeepNoteDraft(key, doc)
}
func (s *TodoService) NoteDrafts(offset int) ([]todo.NoteDraft, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core().NoteDrafts(offset)
}
func (s *TodoService) ForgetNoteDraft(key string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core().ForgetNoteDraft(key)
}
func (s *TodoService) NoteHistory(id string, offset int) ([]todo.Note, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core().NoteHistory(id, offset)
}
func (s *TodoService) NoteVersion(id string, version int64) (todo.Note, error) {
	if err := s.ready(); err != nil {
		return todo.Note{}, err
	}
	return s.core().NoteVersion(id, version)
}
func (s *TodoService) RecoverNote(id string) (todo.NoteDocument, error) {
	if err := s.ready(); err != nil {
		return todo.NoteDocument{}, err
	}
	return s.core().RecoverNote(id)
}
func (s *TodoService) PurgeNote(id string, version int64) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core().PurgeNote(id, version)
}
func (s *TodoService) NoteTemplates() ([]todo.NoteTemplate, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core().NoteTemplates()
}
func (s *TodoService) SetNoteTemplate(t todo.NoteTemplate, remove bool) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core().SetNoteTemplate(t, remove)
}
func (s *TodoService) NoteLinks(ids []string) ([]todo.NoteLink, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core().NoteLinks(ids)
}
func (s *TodoService) ConvertNoteList(id string, version int64, first, last int) (todo.NoteDocument, error) {
	if err := s.ready(); err != nil {
		return todo.NoteDocument{}, err
	}
	return s.core().ConvertNoteList(id, version, first, last)
}
func (s *TodoService) ImportMarkdown(files []todo.MarkdownFile) (int, error) {
	if err := s.ready(); err != nil {
		return 0, err
	}
	return s.core().ImportMarkdown(files)
}
func (s *TodoService) ExportMarkdown(ids []string) ([]todo.MarkdownFile, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core().ExportMarkdown(ids)
}

func (s *TodoService) BulkEdit(q todo.BulkRequest, apply bool) (todo.BulkImpact, error) {
	if err := s.ready(); err != nil {
		return todo.BulkImpact{}, err
	}
	return s.core().BulkEdit(q, apply)
}
func (s *TodoService) TagUsage() ([]todo.TagUse, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core().TagUsage()
}
func (s *TodoService) TagTasks(tag string, offset int) ([]todo.NoteLink, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core().TagTasks(tag, offset)
}
func (s *TodoService) MergeTag(plan todo.TagMerge, apply bool) (todo.TagMerge, error) {
	if err := s.ready(); err != nil {
		return todo.TagMerge{}, err
	}
	return s.core().MergeTag(plan, apply)
}

func (s *TodoService) SaveTagsIfCurrent(tags, expected []todo.Tag) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core().SaveTagsIfCurrent(tags, expected)
}

func (s *TodoService) ReadNoteDraft(key string) (todo.NoteDraft, error) {
	if err := s.ready(); err != nil {
		return todo.NoteDraft{}, err
	}
	return s.core().ReadNoteDraft(key)
}
