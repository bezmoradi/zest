# Images

You can show the model an image along with a prompt. Zest sends each image as an image block in the user message, before the prompt's text, and keeps it in the session journal, so a resumed session sends it again. During a run, Enter sends it with your message to [the current task](commands.md#messages-during-a-run), and Alt+Enter queues it. While the [builder](builder.md) works it goes to the main model, which can tell the builder about it only in words.

The model can also open an image file itself with the [`read` tool](read.md): the image comes back inside the tool's result, through the same size checks and scaling as below, and the journal keeps it the same way.

## Ways to attach an image

| Where | How |
|---|---|
| Session | **Ctrl+V** reads an image from the system clipboard (below). |
| Session | **Drag an image file into the terminal**, or paste its path. When a paste is nothing but one or more paths to image files (absolute, `~/…` or `file://…`, quoted or with `\`-escaped spaces, as terminals write a dropped file; one path alone may also have plain spaces, and a no-break space, as macOS puts before `PM` in a screenshot's name, never ends a path), each becomes a chip. |
| Session and `--print` | **`@path`**: an `@` before a path, such as `@screenshot.png` or `@docs/flow.gif`, attaches that file. |
| Session and `--print` | **A path written in the prompt**, such as `./shot.png` or `/tmp/before.jpg`: a word holding a `/`, or starting with `~/` or `file://`, attaches the file it names. A bare name such as `logo.png` is plain text; write `./logo.png` or `@logo.png` to attach it. |
| `--print` | **`--image <file>`**, repeatable. It works only with `--print`. A prompt may name the first one by its label, such as `[image 1: shot.png, 84.2 KiB]`, the second as `image 2`, and so on; Up then ties each to its label when you open the session. |

### The chip

An attached image shows in the input as a chip with its name and size, such as `[image 1: shot.png, 84.2 KiB]`; an image from the clipboard is named `clipboard`. The chip's text is part of the prompt the model reads, so you can refer to `image 1`.

- **Editing:** Backspace or Delete removes a chip whole wherever in it the cursor stands, and Alt+U, Alt+L, Alt+C and Ctrl+T leave it alone. When you type inside it, the image isn't sent, and Zest says so.
- **Numbers** go on through the session: the next prompt's first image after `image 1` is `image 2`, so a number names one image for you and the model, also when queued prompts come back to the input together.
- **A chip you remove before sending** gives its number back only when no chip or label in your input, your queued prompts or what you were typing has a higher one. With `image 1` and `image 2` attached, removing `image 1` leaves `image 2` as it is, and the next image is `image 3`. A label Up brings back without its image keeps its number too, so a new image never takes it.
- **An image found through `@path` or a written path** is listed under your prompt in the transcript, numbered after the chips.
- **With `--print`,** stderr says `zest: attached image <name> (<media type>, <size>)` for each image.

### A prompt you send again

When Up or `/fork` brings a prompt back and you send it unchanged, it sends the images the first send sent and no other, also when it was queued in between and Up or a stopped run gave it back. A path inside a text you had pasted, or one that named no image then, attaches nothing now either. Once you edit the prompt, every path in it counts as one you wrote.

An image whose file is gone or has moved is still sent, as a chip at the prompt's end or from the path in the prompt that now holds the same file; a file that changed in its place is sent as it is now.

### The order

Images go to the model in this order: the chips in the order they appear, then `--image` files in the order given, then the `@path` and written paths in the order written. The same path written twice attaches once.

## What counts as an image

Zest looks only at your own prompt: never at a command's output, a tool result, `AGENTS.md`, a skill or the text behind a `[pasted text]` chip. With `--print`, it looks at a prompt given as arguments, but not at one read from standard input, which is often another command's output; `--image` works either way.

A path attaches only when it names a regular file that exists and whose content starts like a PNG, JPEG, GIF or WebP image; the extension doesn't matter. A written path that names nothing, a folder, a device or a socket, a link that leads to itself, a file Zest can't read or a file that isn't such an image is left as plain text and nothing is said. A dropped or pasted path to such a file is pasted as plain text. `--image` with such a file is an error instead: `--print` exits with code 2 before anything is sent.

An image Zest finds but can't send, such as a WebP image above the limits below or a file that starts like an image but can't be read, is never dropped silently: `--print` exits with code 2 before anything is sent; in the session, a prompt naming it isn't sent, the error shows and your input stays, and a dropped one is pasted as text with a warning.

## Size limits

Zest keeps every image inside what the Anthropic Messages API takes, whatever else the conversation holds:

| Limit | Value | Why |
|---|---|---|
| Pixels on the longest side | 2000 | The API takes up to 8000, but only 2000 once a request holds more than 20 images, and a conversation resends its earlier images with every request. The model scales a larger image down before reading it anyway. |
| Bytes per image | 3.75 MiB | The API takes 5 MB per image after base64 encoding. |
| Images per prompt | 20 | |
| Bytes per prompt | 15 MiB | Keeps a prompt well inside the API's 32 MB request limit. |
| File size Zest reads | 64 MiB | |

A PNG, JPEG or GIF image above the pixel or byte limit is scaled down, keeping its shape, until it fits: a JPEG stays a JPEG (quality 85, with its EXIF orientation applied first, so a phone photo isn't turned on its side), and a PNG or GIF becomes a PNG (a GIF's first frame). The chip and the `--print` notice give the size sent and say what was scaled. Zest can't scale a WebP image down, so a WebP image above a limit is refused with the reason: convert it to PNG or JPEG first. An image of more than 50 megapixels is refused rather than decoded. More than 20 images, or more than 15 MiB of them, in one prompt is refused: the session shows the error and keeps your input, and `--print` exits with code 2.

Reading and scaling a large image can take a second or more. The session goes on meanwhile: after 0.3 seconds a hint says `reading the image; Ctrl+C stops it` until they are read, the keys you type wait and follow in order, and Ctrl+C keeps your prompt in the input unsent and drops those keys. When it is the prompt of `zest "<prompt>"`, what you had typed before the session opened stays too, on a line of its own after it. The same hint shows when Zest takes long to look for the images of a prompt that Up, a stopped run or `/fork` brings back; Ctrl+C then brings the prompt back at once, with every image it named by a path as a chip.

The API also refuses a request that holds more than 100 images or more than 32 MB in all, counting every earlier message still in the conversation. A long session with many images can reach that; its requests then fail with the API's error. Start a new session with `/new`. An image the API refuses stays in the conversation too, and goes out with every later prompt: the error names `/fork`, which goes back to before it, and `/new`; under `--print` and in an editor, which have neither, it says to open the session in a terminal or to start over. The same holds for an image the model opened with `read`.

Under OpenAI (`provider.name = "openai"`) the limits are OpenAI's instead: 2048 pixels on the longest side, 10 MiB per image, 20 images and 40 MiB per prompt; the file size Zest reads stays 64 MiB. Google Gemini (`"gemini"`) has the same limits as OpenAI, and takes no GIF, so a GIF always goes as a PNG of its first frame. Grok has OpenAI's limits too, and takes no GIF either. [Servers you added](other-servers.md) have Anthropic's limits, and some of their models take no images: a prompt with one is refused before it is sent, and an earlier prompt's image, or one a tool returned, is left out with a note.

Image tokens are billed as input tokens, so they count toward the run's cost and `agent.max_run_cost_usd` like any other input.

## The clipboard

Ctrl+V asks the operating system's own tool for the clipboard's image; Zest adds no library for it. The tool runs without a terminal and without the API key in its environment, and gets 10 seconds.

| System | Tool |
|---|---|
| macOS | `osascript`, built in, which gives the clipboard's image as PNG |
| Linux on Wayland (`WAYLAND_DISPLAY` set) | `wl-paste` from the `wl-clipboard` package |
| Linux on X11 (`DISPLAY` set) | `xclip` |
| WSL | `powershell.exe` from Windows, which reads the Windows clipboard |

On macOS, Cmd+V pastes only text in most terminals, Terminal.app among them: with nothing but an image on the clipboard, the terminal sends Zest nothing, so press Ctrl+V for an image. Some terminals, such as Rex, save a copied image to a file in the system temp folder and paste its path on Cmd+V; Zest attaches that file like a dropped one, and names it `clipboard` when the file is directly in the temp folder (`TMPDIR`) and its name contains `clipboard`.

When the tool isn't on `PATH`, or the clipboard holds no image, the session says so and the input is unchanged. The Wayland and X11 tools offer whichever of PNG, JPEG, GIF and WebP the clipboard holds, in that order of preference.

## In the journal and in `/export`

A `user_message` record holds each image's name, media type and bytes (base64), as sent, after any scaling ([journal format](journal.md)). The journal keeps the bytes rather than the file's path, so resuming sends exactly the image the model saw even after the file changed, moved or was deleted, and a clipboard image, which has no file, can be resumed too. The journal file grows by the size of each image.

`/export` writes a line such as ``*Attached image `shot.png` (image/png, 84.2 KiB).*`` under the prompt, never the image's bytes. The log records how many images a run started with, never their bytes or names.
