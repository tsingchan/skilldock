# Contributing to SkillDock

We welcome fixes, reproducible bug reports and documentation improvements in English or Chinese. Read the [community guidelines](CODE_OF_CONDUCT.md) first. Use the [security policy](SECURITY.md) for sensitive reports.

## Before you start

Look for an existing issue. For a large change, describe the workflow and the expected result before investing time in a patch. Small fixes can go directly into a pull request.

1. Fork the repository and create a branch from `main`.
2. Follow the [development guide](docs/development.md) to run the app and tests.
3. Keep each patch focused. Run `gofmt` on changed Go files and preserve strict TypeScript checks.
4. Test with disposable fixtures. Use a temporary home directory, application data directory, installation lock and a local Git repository for write tests.
5. Open a pull request with the user-visible change, platform coverage and remaining risks. Use fictional data for screenshots.

## Checks for changes that write files

- Keep user, agent and project installations separate, especially when names match.
- Verify that canceling leaves both the installation and lock file unchanged.
- Test added configuration files, simultaneous edits, broken downloads, missing baselines and symlink or junction behavior as applicable.
- Keep configuration contents, credentials, private remotes and personal paths out of logs and examples.

Changes to the pinned Skills CLI should include a review of its output, paths, lock formats and the agent catalog. Update both READMEs for user-facing behavior. Contributions are provided under the [MIT License](LICENSE).
