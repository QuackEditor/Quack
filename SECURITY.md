# Security

## Report vulnerabilities privately

[Report a vulnerability](https://github.com/QuackEditor/Quack/security/advisories/new) if a project, file or extension can make Quack do any of the following without authorization.

- Expose private files, credentials, tokens or other sensitive information.
- Read, change or delete files outside the workspace.
- Run code or start a program without required approval.
- Bypass Quack’s permission checks or use permissions granted to a different project or extension.

Include your Quack version, operating system, steps to reproduce and what an attacker could access or do. Use fake secrets and sample files. If you’re unsure whether a permission boundary was crossed, report privately.

See [Project permissions and privacy](docs/project-security.md) for what each approval covers, which programs can access files outside the project and what Quack saves locally.

## Private pull requests and advisories

Keep fixes for undisclosed vulnerabilities in a private pull request linked to the report. Include a regression test when possible.

Publish a security advisory for confirmed vulnerabilities in released versions. Explain who is affected, the impact and how to upgrade or work around the issue.

## Regular bugs

Use [public issues](https://github.com/QuackEditor/Quack/issues) and regular pull requests for crashes, freezes, slowdowns and UI bugs. An unusable window alone does not qualify as a security issue. If the same bug also exposes data or bypasses permissions, report it privately.
