# Web search

`web_search` and `web_fetch` are **off by default**. Enable with
`GIF_WEBSEARCH=<backend>` or `websearch: <backend>` in `gif.yaml`.

Backends: `duckduckgo` (keyless HTML scrape), `searxng` (self-hosted),
`brave`, `tavily`, `exa` (API keys via env, see `gif.yaml.example`).

Safety: results are wrapped as untrusted content; `web_fetch` refuses
private, loopback, link-local and CGNAT addresses (checked at dial time);
the guard denies queries/URLs that look like secrets or secret filenames.

Note: live backends were verified with local fakes only.

## Screenshots

![session](assets/gif-tui-session.png)
![workspaces](assets/gif-tui-dialog.png)
