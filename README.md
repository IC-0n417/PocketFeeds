# PocketFeeds for OnionOS

PocketFeeds is an experimental, unofficial, read-only Reddit client for the
Miyoo Mini Plus running OnionOS. It connects directly to public Reddit pages;
no PocketFeeds server, Reddit account, or API key is required.

## What works

- Home, Popular, and saved subreddit feeds
- Hot, New, and Top sorting
- Add any public subreddit to the local sidebar
- Search public Reddit posts
- Text, link, image, and gallery posts
- Public comments with threaded replies when Reddit provides the relationship data
- Automatic feed pagination, local cache, and a movable reading magnifier

## Current limitations

- PocketFeeds is read-only: login, voting, posting, messaging, and moderation are not supported.
- Private, quarantined, age-gated, and account-only content is not available.
- Reddit may return `403` or `429`; some posts or comments can therefore be temporarily unavailable.
- Video playback is not supported.
- It has currently been tested only on Miyoo Mini Plus with OnionOS.

## Install

1. Download `PocketFeeds-OnionOS-0.1.0.zip` from [Releases](https://github.com/IC-0n417/PocketFeeds/releases).
2. Extract the archive to the root of the OnionOS SD card. It installs to `App/PocketFeeds`.
3. On the console, open Apps and refresh the app list if PocketFeeds is not visible.

## Controls

- `Up/Down`: scroll
- `A` or `Y`: open a post
- `B` or `MENU`: go back or exit
- `Left`: focus the community sidebar
- `Right`: return to the feed or change Hot/New/Top
- `L1/R1`: jump between posts
- `X`: search; inside a post, toggle the magnifier
- `START`: refresh; on the keyboard, submit

See [PRIVACY.md](PRIVACY.md) for the exact local and network data behavior.

PocketFeeds is not affiliated with, endorsed by, or sponsored by Reddit, Inc.
