package main

import (
	"changeme/internal/todo"
	"os"
)

func (s *TodoService) TaskFiles(logicalID string) ([]todo.TaskFile, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core().TaskFiles(logicalID)
}
func (s *TodoService) ReadTaskFile(logicalID, id string) (todo.FileEdit, error) {
	if err := s.ready(); err != nil {
		return todo.FileEdit{}, err
	}
	return s.core().ReadTaskFile(logicalID, id)
}
func (s *TodoService) SaveTaskFile(logicalID, id string) (string, error) {
	f, err := s.ReadTaskFile(logicalID, id)
	if err != nil {
		return "", err
	}
	path, err := s.app.Dialog.SaveFile().SetFilename(f.Name).PromptForSingleSelection()
	if err != nil || path == "" {
		return "", err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	_, err = file.Write(f.Content)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}

func (s *TodoService) GlobalSearch(text string, offset int) ([]todo.SearchResult, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core().GlobalSearch(text, offset)
}

func (s *TodoService) TaskChanges(search string) (todo.ChangeList, error) {
	if err := s.ready(); err != nil {
		return todo.ChangeList{}, err
	}
	return s.core().TaskChanges(search)
}
func (s *TodoService) UndoChange(revision string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core().UndoChange(revision)
}
func (s *TodoService) RestoreBranch(id, parent string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core().RestoreBranch(id, parent)
}
func (s *TodoService) DeleteImpact(rootID, id string) (map[string]int, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core().DeleteImpact(rootID, id)
}

func (s *TodoService) LocateTask(id string) error {
	if err := s.ready(); err != nil {
		return err
	}
	if err := s.ShowWindow("main"); err != nil {
		return err
	}
	s.app.Event.Emit("todo:locate-task", id)
	return nil
}
func (s *TodoService) Collections(kind string) ([]todo.TaskCollection, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core().Collections(kind)
}
func (s *TodoService) SaveCollection(c todo.TaskCollection) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core().SaveCollection(c)
}
func (s *TodoService) RemoveCollection(id string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core().RemoveCollection(id)
}
func (s *TodoService) UseTemplate(id, day string) (string, error) {
	if err := s.ready(); err != nil {
		return "", err
	}
	return s.core().UseTemplate(id, day)
}
func (s *TodoService) SplitTask(c todo.Command, lines []todo.BranchLine) ([]todo.Task, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.core().SplitTask(c, lines)
}
func (s *TodoService) MoveSiblings(ids []string, parent, beforeID, revision string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core().MoveSiblings(ids, parent, beforeID, revision)
}

func (s *TodoService) PurgeBranch(id string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.core().PurgeBranch(id)
}
