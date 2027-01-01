# Run a project task

Build or test your project without retyping the command.

Press **Ctrl+Shift+B** or choose **Run Task**. Pick a task and confirm the command to run it in a dedicated terminal tab at the project root. **Ctrl+F5** runs the last confirmed command again, replacing the previous tab for that task.

Use **Stop Task** or close the tab to cancel a running task. Quack does not run tasks on project open. Commands operate on saved files and can execute project code, so only run tasks you trust. Task execution is disabled in restricted projects. SSH tasks require [remote tools](offline.md).

## Add your own tasks

Quack lists root Makefile targets, Go build/test/vet for a Go module, Cargo commands, and package.json scripts using npm or Bun. Discovery reads manifests without executing them. To add your own commands, include a **tasks** object in `.quack/settings.json`.

Each array contains an executable followed by separate arguments. Paths with spaces need no extra quoting.

```json
{
  "tasks": {
    "Check editor": ["go", "test", "./cmd/quack", "-run", "TestFind"],
    "Build": ["make", "all"]
  }
}
```

## Jump to the source

Ctrl-click a location in task output to open the corresponding project file. Quack also collects up to 500 locations per run in Problems, including diagnostics like `src/main.go:12:8: undefined name` and `src/app.ts(4,9): error TS123`. Rerunning the task clears its previous diagnostics.
