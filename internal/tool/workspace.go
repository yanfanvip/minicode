package tool

// NoteWorkspaceDir returns the directory key for persisted notes and doc-index
// note associations. Prefer the project root over a task worktree checkout.
func NoteWorkspaceDir(tctx Context) string {
	if tctx.ProjectDir != "" {
		return tctx.ProjectDir
	}
	return tctx.SessionDir
}
