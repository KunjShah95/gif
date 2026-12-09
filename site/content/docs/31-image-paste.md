# Image paste and vision input

Ways to attach a picture in the TUI (compose and session screens):

| Method | Notes |
|---|---|
| `ctrl+v` | Pastes an **image from the clipboard** (screenshot, "copy image"); falls back to clipboard text (a path is attached if it names an image) |
| `/paste` | Same as `ctrl+v` as a slash command |
| Drag & drop / paste a path | Handles quotes, `\ ` escaped spaces and `file://` URIs |
| Paste a `data:image/…;base64,…` URI | Decoded and saved |
| `/attach <path>`, `-image pic.png` | As before |
| `/images`, `/unimage <n\|all>` | List or remove attachments |

Clipboard backends need no cgo: Linux `wl-paste` or `xclip`, macOS `pngpaste`
(or built-in `osascript`), Windows PowerShell. Pasted images are saved to
`<workspace>/.gif/pastes/`.

Before sending, every image is **sniffed from its bytes** (a renamed text file
is refused), downscaled to at most 2048 px on the longest edge (cheaper vision
tokens, within every provider's limit), and capped at 5 MB.

## Preview

Attaching an image (paste, drop, `/attach`) draws a thumbnail and caption
(name · size · dimensions) in the transcript, so a wrong paste is caught before
you send. `/preview` opens a larger view. Thumbnails use half-block characters
(each cell = two pixels), so they work in any colour terminal with no graphics
protocol; webp shows a caption only.
