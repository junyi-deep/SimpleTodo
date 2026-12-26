package main

import "changeme/internal/todo"

func registerReview(methods map[string]any, e *todo.Engine) {
	methods["TagUsage"] = e.TagUsage
	methods["SaveTagsIfCurrent"] = e.SaveTagsIfCurrent
	methods["TagTasks"] = e.TagTasks
	methods["MergeTag"] = e.MergeTag
	methods["BulkEdit"] = e.BulkEdit
	methods["ReviewReport"] = e.ReviewReport
	methods["ReviewDraft"] = e.ReviewDraft
	methods["ReadNote"] = e.ReadNote
	methods["RelatedNotes"] = e.RelatedNotes
	methods["NoteList"] = e.NoteList
	methods["SaveDocument"] = e.SaveDocument
	methods["KeepNoteDraft"] = e.KeepNoteDraft
	methods["NoteDrafts"] = e.NoteDrafts
	methods["ReadNoteDraft"] = e.ReadNoteDraft
	methods["ForgetNoteDraft"] = e.ForgetNoteDraft
	methods["NoteHistory"] = e.NoteHistory
	methods["NoteVersion"] = e.NoteVersion
	methods["RecoverNote"] = e.RecoverNote
	methods["PurgeNote"] = e.PurgeNote
	methods["NoteTemplates"] = e.NoteTemplates
	methods["SetNoteTemplate"] = e.SetNoteTemplate
	methods["NoteLinks"] = e.NoteLinks
	methods["ConvertNoteList"] = e.ConvertNoteList
	methods["ImportMarkdown"] = e.ImportMarkdown
	methods["ExportMarkdown"] = e.ExportMarkdown
}
