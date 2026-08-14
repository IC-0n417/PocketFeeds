# Privacy

PocketFeeds has no accounts, telemetry, analytics, advertising, or developer-operated server.

The app connects directly to Reddit and Reddit/Imgur image hosts to retrieve public posts,
comments, and images. Those services can see the user's public IP address and the PocketFeeds
user agent, just as they can for other direct clients.

On the SD card, PocketFeeds stores the chosen community list, public feed/comment caches,
downloaded image caches, and a small rotating diagnostic log. Search queries are not saved.
The log records request results and timing, but not search text, post IDs, IP addresses, Wi-Fi
credentials, or device identifiers. These files remain under `App/PocketFeeds` and can be
removed by deleting that directory.
