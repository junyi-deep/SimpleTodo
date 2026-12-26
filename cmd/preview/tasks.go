package main

import "changeme/internal/todo"

func registerTasks(methods map[string]any, e *todo.Engine) {
	methods["GlobalSearch"] = e.GlobalSearch
	methods["TaskChanges"] = e.TaskChanges
	methods["UndoChange"] = e.UndoChange
	methods["RestoreBranch"] = e.RestoreBranch
	methods["PurgeBranch"] = e.PurgeBranch
	methods["DeleteImpact"] = e.DeleteImpact
	methods["Collections"] = e.Collections
	methods["SaveCollection"] = e.SaveCollection
	methods["RemoveCollection"] = e.RemoveCollection
	methods["UseTemplate"] = e.UseTemplate
	methods["SplitTask"] = e.SplitTask
	methods["MoveSiblings"] = e.MoveSiblings
	methods["TaskFiles"] = e.TaskFiles
	methods["ReadTaskFile"] = e.ReadTaskFile
}
