# Third-party notices

PocketFeeds source code is licensed under the MIT License in `LICENSE`.

The compiled binary contains the Go standard library, distributed under the BSD-style terms in
`LICENSES/GO-BSD-3-Clause.txt`.

The release package contains the Mozilla CA certificate bundle distributed by the curl project.
Its source and snapshot information are recorded in `App/PocketFeeds/CA-BUNDLE-SOURCE.txt`; the
certificate data is distributed under the Mozilla Public License 2.0.

PocketFeeds uses the `curl` executable supplied by OnionOS when the Go HTTP client is incompatible
with a particular network response. PocketFeeds does not redistribute that executable.
