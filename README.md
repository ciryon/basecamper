# basecamper

A chat-first terminal UI for Basecamp: Campfires and Pings, with projects and
their tools one keypress away. Built on the official Basecamp Go SDK; the
`basecamp` CLI is only used to sign in.

## Install

    go install github.com/ciryon/basecamper/cmd/basecamper@latest

or, from a checkout, `go install ./cmd/basecamper`. Needs Go 1.26+ and a signed-in [Basecamp CLI](https://github.com/basecamp/basecamp-cli)
somewhere you can run it.

## Configure

`~/.config/basecamper/config.toml`:

    # Prints an access token. Default: "basecamp auth token".
    # To borrow a login from another machine: "ssh otherhost basecamp auth token"
    token_command = "basecamp auth token"

    # Account ID, from `basecamp auth status`.
    account = "1234567"

    # auto (default): Omarchy's current theme when run on an Omarchy machine,
    # otherwise the terminal's own colours. Or: terminal, ember, moss, dusk.
    theme = "auto"

    # Image thumbnails in chats are on by default. Inside tmux they need
    # `set -g allow-passthrough on`. To turn them off, or to force how they
    # are drawn (kitty, sixel, iterm2, halfblocks):
    # no_images = true
    # image_protocol = "kitty"

    # People's pictures next to their names, where the terminal draws real
    # pictures (not with halfblocks). To turn them off:
    # no_avatars = true

    # Optional safety net: only allow posting in these project IDs.
    # Everything else, pings included, becomes read-only. Omit to post anywhere.
    # write_allow = [12345678]

`basecamper --check` verifies the login and prints what it can see.

Credentials are never stored by basecamper: it asks `token_command` for a
token every few minutes. Do not copy the CLI's credentials between machines;
Basecamp's refresh tokens rotate and the copies sign each other out.

Unread conversations get a `●` in the sidebar and a 🟡 in the terminal's
window title. Opening a conversation marks it read on Basecamp, as do
new messages arriving while it is on screen.

## Using it

Everything is reachable with the arrow keys, enter and esc. The footer shows
the keys for where you are, and `?` lists them all.

| Where | Keys |
| --- | --- |
| Anywhere | `← →` move between sidebar, messages and composer · `ctrl+j` jump to anything · `/` search the open conversation · `?` or `F1` help · `q` quit |
| Sidebar | `↑ ↓` move within a section · `tab` next section · `enter` open · `r` refresh · `●` marks unread |
| Messages | `↑ ↓` select (past the top loads older ones) · `e` edit your own message · `d` download its files · `o` open in browser · `y` copy link |
| Composer | `enter` send · `alt+enter` new line · `@` then `tab` to mention · `ctrl+o` attach a file · `↑` browse messages |
| Project page | arrows choose a tool · `enter` opens Campfire here, other tools in the browser |

To attach a file, drag it onto the terminal or press `ctrl+o` and pick it;
it waits above the composer until you press `enter` (`esc` removes it).
Downloads go to your Downloads folder.

Write Markdown for formatting: `*italic*`, `**bold**`, `~~struck~~`,
`` `code` ``, `# heading`, `- list`, `1. list`, `> quote`, fenced code and
`[named](links)`. A message without any of that is sent as plain text.
Editing a message shows it as Markdown again. `ctrl+l` sends pictures to the terminal again
if they go missing.

The open conversation refreshes every 4 seconds (every 30 when you are idle),
the sidebar every 30.

## Not yet

Real-time updates over Basecamp's event stream, pictures inside rich-text
messages, boosts, replies, deleting lines, mouse support.

## Development

    go test ./...

`internal/bc` is the only package that talks to Basecamp; `bc.Fake` stands in
for it in the UI tests.

## License

MIT. basecamper is an independent project, not affiliated with or endorsed by
37signals. Basecamp and Campfire are their trademarks.
