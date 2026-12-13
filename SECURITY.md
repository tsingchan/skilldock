# Security policy

## Report a vulnerability

Use [GitHub private vulnerability reporting](https://github.com/tsingchan/skilldock/security/advisories/new). Reports in English or Simplified Chinese are welcome. Please do not open a public issue with sensitive details.

Include the SkillDock version, operating system, installation scope, a minimal reproduction using fictional files, the expected behavior and the potential impact. Never send working credentials, complete lock files, backup archives, or real configuration files. If a secret has been exposed, revoke or rotate it first.

The current public preview receives security fixes. There is no long-term support branch or guaranteed response time. The maintainer will investigate and coordinate disclosure through GitHub.

## Trust boundaries

- Review a skill's source and diff before authorizing a change. A skill can change what an agent reads or executes.
- Add only trusted projects. Checks use Git remotes found in installation records and can use your account's existing repository access.
- The optional web interface is for a trusted local machine. Do not expose its loopback port through a proxy or tunnel.
- Treat local backups, activity history and the CLI cache as private. See [Privacy and recovery](docs/privacy.md) for what is stored and when it expires.
- Download previews from [this repository](https://github.com/tsingchan/skilldock/releases). Check the SHA-256 digest. A matching digest verifies file integrity but does not replace a platform signature.
