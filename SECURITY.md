# Security Policy

Only the latest PocketFeeds release is supported.

To report a vulnerability, use **Report a vulnerability** on this repository's Security tab.
Please do not disclose an exploitable issue in a public GitHub issue. Include reproducible
steps and only the smallest necessary, sanitized log excerpt.

PocketFeeds never requests Reddit credentials, does not listen on a network port, and does not
run as a background service. Network redirects are restricted to the Reddit and supported image
host allowlist; response and decoded-image sizes are bounded. Runtime files are created with
owner-only permissions where OnionOS supports them.

Official release archives include a SHA-256 checksum. Modified binaries from third-party mirrors
are outside the project's security boundary.
