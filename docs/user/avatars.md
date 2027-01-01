# Choose author pictures

Use local initials or decide what to share with a Git host.

**Settings → Preferences → Git & tools → Author avatars** controls the graph, search results, file history, commit details and blame. Hover over an author in blame to see the name and email recorded in Git.

- **Local initials only** is the default. Quack draws initials in a consistent color without contacting an avatar service.
- **Disabled** hides avatars and makes no avatar requests.
- **Remote avatars** shows initials while Quack looks up visible authors. It tries the repository's Git host, then Gravatar, and keeps the initials if neither has a picture. Each network request runs in a separate `quack-ext` process that exits when the request finishes. Cached pictures need no helper.

## What gets sent

Quack picks the host from the `origin` remote, or from the first other remote on a supported host:

| Host | What Quack asks |
|---|---|
| GitHub | [Commits API](https://docs.github.com/en/rest/commits/commits#get-a-commit) |
| GitLab.com | [GraphQL API](https://docs.gitlab.com/api/graphql/) |
| Bitbucket Cloud | [Commits API](https://developer.atlassian.com/cloud/bitbucket/rest/api-group-commits/) |
| Codeberg and Gitea.com | Their Gitea-compatible commits API |
| Gitee | Its commits API |

Quack sends the host the repository name and a commit ID. If the host can't identify the author of a local commit, Quack checks the remote-tracking branches for a published commit with the same author email and tries its ID. Self-hosted servers and other hosts go straight to Gravatar.

## Private projects and missing pictures

For private repositories, Quack uses the credential Git has saved for that host, without prompting. For GitHub it first tries `GH_TOKEN`, `GITHUB_TOKEN` and the GitHub CLI login. If the host refuses the credential, Quack asks again without it.

GitHub noreply addresses already contain an account ID or username, so Quack gets those pictures from GitHub whichever host the repository uses. Bots such as GitHub Actions show their app's logo in GitHub repositories.

If the host has no picture, Quack sends a [SHA-256 hash of the normalized email](https://docs.gravatar.com/rest/hash/) to Gravatar. When the host itself points to a Gravatar, Quack requests that one.

## Refresh a picture

Remote mode stores image URLs and thumbnails in `quack/git-avatars` under the operating system's cache directory. Cached pictures work offline. Quack refreshes them after seven days and remembers missing pictures for six hours. Temporary errors get a shorter retry interval.

Switching to either local mode cancels pending requests and leaves the disk cache in place.

To refresh an outdated picture, open **Settings → Preferences → Git & tools**, click **Clear caches** and press `Ctrl+,` to return to Git. With **Remote avatars** enabled, Quack looks up visible authors again without losing your place in history.
