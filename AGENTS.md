Read ARCHITECTURE.md before any session, when it exists, so that you understand the system and know where to look for files.

Create a new branch from `main` for every commit set. Never commit to `main` directly. If we are in a branch already, stay there.

Commit after each task is complete. Use semantic commits (feat, fix, docs, etc.).

Run `make` after you complete a task to rebuild dev.

Do not run the full tests. They run on CI.

Prompt to push and create a PR after work is complete and turn on auto-merge. Clean up the branches after the PR is auto-merged locally and remotely.

After every new release, update the website in gh-pages with the new targets and version.
