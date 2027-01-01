# Connect an account

Sign in and work with issues and pull requests.

Some extensions can use your account on a service. Quack asks for the login, not the extension, and the choice counts for one project. You can paste a token, use the login that Git has for the same site, or let Quack run a program such as `gh` if the extension names one. The approval shows the whole command.

- The extension never sees the token. Quack adds it only to requests to that one server and doesn't follow redirects with it.
- Quack checks whose token it is. If the login is missing or belongs to someone else, the request fails. It never uses another login instead, and ignores `GH_TOKEN` and other variables that end in `_TOKEN`.
- Before an extension changes something with your login, Quack shows the account, the address and the content. Nothing is sent until you choose **Send**.
- Quack saves pasted tokens and API keys in macOS Keychain, Windows Credential Manager or a Linux Secret Service keyring. On Linux, make sure your desktop keyring is running and unlocked. If Quack cannot save a new credential, it warns you and keeps it in memory for this session.
- Older credentials saved through Git migrate on first use. Quack checks that the keyring can return the secret before asking Git to remove its copy.

A login from Git may lack the rights that a service wants for its API. `git push` can use another account than the login, for example your SSH key.

## Issues & Pull Requests

[This extension](https://github.com/QuackEditor/quack-ext-issues) has its own repository. Install it from `https://github.com/QuackEditor/quack-ext-issues.git`. It lists issues and pull requests from GitHub and GitLab, shows checks, checks out pull requests and creates them.

**Only allow extensions you trust.** They run in a separate process and can only use what Quack offers them, but that is not a sandbox of the operating system.
