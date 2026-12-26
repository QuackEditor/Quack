Read ARCHITECTURE.md before any session, when it exists, so that you understand the system and know where to look for files.

Create a new branch from `main` for every commit set. Never commit to `main` directly. If we are in a branch already, stay there.

Commit after each task is complete. Use semantic commits (feat, fix, docs, etc.).

Do not run the full tests until the work is complete and you are asked to push and create a PR.

Run `make` after you complete a task to rebuild dev.

After creating a PR turn on Auto fix and merge the PR when CI passes. Clean up the branches afterwards locally and remotely.

After every new release, update the website in gh-pages with the new targets and version.
