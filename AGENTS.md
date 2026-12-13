# SkillDock

See [Development](docs/development.md) for tool versions, build commands and platform checks. Run the frontend build before Go tests on a fresh checkout.

Keep shared behavior in `internal/watch`. Use the same validation for Wails and the optional loopback interface. Use disposable homes and local Git repositories for write tests. Never check real skill data, credentials, logs, or release binaries into source control. Keep the English and Simplified Chinese READMEs aligned.
