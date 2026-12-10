# tally-bot

A Discord bot made of feature modules (`ping-groups`, `music`, `hook`,
`suggestions`; see Rules). The `ping-groups` module makes short-lived ping
groups. `/ping create` opens a form (name,
description, duration, slots); the bot makes a non-mentionable role with no
permissions, named `⏳ <name>`, and posts a card with Join, Leave, Ping now, End and a reminder
select. When the group ends the role is deleted and the card greys out.

- Durations: 1h, 3h, tonight (02:00 America/New_York), 24h or custom (15m to 72h).
- End: the creator, or anyone with Manage Messages.
- Creation is refused once a server has 240 roles (Discord caps at 250).
- Gateway intent: Guilds only (plus Message Content with suggestions or music links). Permissions: View Channel, Send Messages,
  Manage Roles (`268438528`). The bot's role must sit above the group roles.
- Role sweep, at startup per server and every 15 minutes: ends overdue groups and deletes
  roles the bot made but no longer tracks. An untracked role is deleted only if it has no
  permissions, colour, icon, hoist or mention, and is named `⏳ …` or the audit log shows
  the bot created it (that check needs View Audit Log, optional). Each deletion is logged.

## Setup

1. Create an application at discord.com/developers, add a bot, copy its token.
   Leave the privileged intents off.
2. Invite it:
   `https://discord.com/oauth2/authorize?client_id=<APP_ID>&scope=bot+applications.commands&permissions=268438528`

## NixOS

```nix
{
  inputs.tally-bot.url = "github:desocketed/tally-bot";
  # in a module:
  imports = [ inputs.tally-bot.nixosModules.default ];
  services.tally-bot.enable = true;
}
```

The old `services.ping-groups.*` options still work and are renamed to
`services.tally-bot.*` with a warning. The old `PING_GROUPS_*` environment
variables are still read as a fallback (each use logs a warning) and will be
dropped.

The service stays off until `/etc/tally-bot/token` exists (mode 0600, root);
creating the file starts it. State lives in `/var/lib/tally-bot/state.json`.
An optional `/etc/tally-bot/config.toml` takes `log_level`, `token_file`,
`data_path`, `command`, `rules_file` (see Rules) and `[suggest]` (see
Suggestions).

## Command name

The slash command is `/ping create` by default. If that collides with another
bot, set `command` in the config (or `TALLY_BOT_COMMAND`; on NixOS
`services.tally-bot.command`) to another name, giving `/<name> create`. Two
words, like `name group`, register `/name group create`. Restart the bot to
re-register; Discord can take a moment to show the change.

## Rules

Every feature is a module: `ping-groups`, `music`, `hook` (mention hook),
`suggestions` and `chime` (unaddressed messages to the hook). A rules file says where each one is on. It is required: point
`rules_file` (or `TALLY_BOT_RULES`; on NixOS `services.tally-bot.rulesFile`)
at it. The file is re-read every few seconds: an edit takes effect without a
restart, and an invalid edit is logged as a warning and the old rules stay.

```toml
[server.123456789012345678]      # a whole server
ping-groups = "on"
music = "stable"

[channel.223456789012345678]     # a channel or a thread
music = "beta"
hook = "on"
```

Modes are `"on"`/`"off"`, and for `music` `"stable"`/`"beta"`/`"off"` (beta is
the service-link row, Mine and key forms below; stable is the plain YouTube
reply). The most specific rule wins: a channel rule beats its server's, a
thread's own rule beats its parent channel's, and a thread with none inherits
its parent's. A rule only speaks for the module it names. Anything with no
rule is off, so a new server starts with every module off. An unknown module,
mode or ID refuses to start. Slash commands, buttons and modals where
`ping-groups` is off get an ephemeral "only available in the test thread"
answer and change nothing. The log lists what is on where at startup.

A channel where the bot lacks View Channel or Send Messages (Send Messages in
Threads, in a thread) is a hard off: every module is off there whatever the
rules say. This is read from the cached permissions, so it costs no request.

### Settings panel

A member with Manage Channels (channel or thread) or Manage Server (also the
whole server) mentions the bot with just `settings`. The bot replies with an
"Open settings" button; the button opens the panel as an ephemeral message,
seen only by that member. It has a scope select (this channel, this thread,
whole server) and one select per module (on/off, music stable/beta/off, and
Inherit to drop the scope's own rule). Permissions are checked again on every
interaction. A change rewrites the rules file atomically (temporary file in
the same directory, then rename) and takes effect at once; the file is sorted
and comments in it are not kept, so the rules file's directory must be
writable by the bot. A rules file that does not parse is never overwritten.
The panel works where every module is off, so a new server can be set up from
its first channel.

To get a thread ID: Discord Settings, Advanced, enable Developer Mode; then
right-click the thread, Copy Thread ID. Commands are global slash commands and
work in threads without extra intents; the bot needs View Channel and Send
Messages in Threads there, and public threads need nothing else.

## Mention hook (optional)

With `TALLY_BOT_HOOK_TO` set, mentions of the bot and replies to it are
forwarded (ids only) to that target, but only where the rules turn `hook` on.
Each goes out as a
`discord-mention` alarm; music service requests (below) go to the same target
as `music-request` alarms.

When at least 2 messages from other bots land in a hook channel (or a thread
under it) within 3 minutes, a `discord-bots` alarm goes to the same target:
`discord-bots: channel=<id> last_message=<id> bots=<distinct bots>; read the
conversation only through the cleanroom`. At most one per channel per 10
minutes, and none within 5 minutes of the bot's own post there. Ids only, kept
in memory.

Where the rules turn both `hook` and `chime` on (`chime` is set in the rules
file only; the settings panel has no room for it), a human message that does
not ping or reply to the bot can raise a `discord-chime` alarm:
`discord-chime: reason=<name|sample> channel=<id> message=<id> author=<id>;
fetch the text only through the cleanroom`. `name` is a message holding the
word "tally" (any case, not inside another word), at most once per channel
per 10 minutes; `sample` is one message per channel per hour after the last
chime there, the first an hour after the channel is first seen.

With `TALLY_BOT_CLEANROOM` set to the cleanroom program as well, the bot runs
it itself on each would-be `discord-mention` or `discord-chime` instead of
raising that alarm: `<cleanroom> [--addressed] --author <id> <channel>
<message> <intent>` (`--addressed` for mentions), with a 120 s timeout, at most
2 runs at once and one per channel (a newer message replaces one still
waiting there). The cleanroom posts by itself; its exit status is the outcome
(0 posted, last output line the reply id; 2 silent; 3 needs approval; 4 skip).
Typing stops when the run ends, whatever the outcome, and the target gets a
`discord-replied: outcome=<posted|reacted|skip|silent|needs_approval|timeout|error>
trigger=<alarm> channel=<id> message=<id> reply=<id> took=<duration>` alarm,
for its information only. Unset, the alarms go out as before.

## Music links (optional, off by default)

With `music = true` (or `TALLY_BOT_MUSIC=1`; on NixOS
`services.tally-bot.music.enable`), a Spotify, Apple Music, Tidal, Deezer or
SoundCloud track link posted where the rules turn `music` on gets a reply,
without a ping, holding the track's official YouTube video
(`https://www.youtube.com/watch?v=…`), which Discord embeds as a player.
Albums, playlists and YouTube links are ignored. With no `music` rule the
feature stays off.

A link nobody replies to alarms the hook once per message. Hosts already
investigated and judged not music can be listed in a plain text file named by
`TALLY_BOT_MUSIC_NOT_MUSIC` (or `not_music_file` in the config): one host per
line, `#` comments and a trailing note allowed, case-insensitive, subdomains
match (`example.com` covers `www.example.com`). The file is re-read when it
changes. A listed host raises no alarm and is logged at debug level; only the
`unrecognised-host` reason is affected.

No API keys: the title and artist come from the link's service (Spotify and
Tidal page meta tags, the iTunes Lookup API, the Deezer API, SoundCloud
oEmbed), then YouTube Music's own web search, filtered to songs, finds the
track. Only its "Songs" results count (catalog audio and official videos);
the top three are checked and one is posted only if the title matches (case,
punctuation and remaster or edit tails aside, and not a live, remix or other
version the original is not) and the main artist matches. When unsure, the
bot says nothing. One lookup runs at a time, 6 s apart, cached for a day.

The service-link buttons, "🎧 Mine" and the Spotify key form below are a beta
(v2). Only where the rules set `music = "beta"` do they appear. Every other music channel gets the
plain reply above: the YouTube link alone, no buttons. Music buttons, selects
and forms used outside the beta channels answer ephemerally that this is a
beta feature. Both lists are logged at startup.

In a beta channel, under the video sits a row of link buttons: YouTube Music, Apple Music (the
keyless iTunes Search API), Deezer (its keyless search) and Spotify, plus the
posted link's own service, which is always there. The same matching rules
apply to each; a service without a confident match is left out; "🎧 Mine" ends the row.

A beta channel also answers YouTube links (`youtube.com/watch?v=`,
`music.youtube.com/watch?v=`, `youtu.be/`), but only for music tracks:
YouTube Music's keyless watch-queue endpoint must class the video as official
audio (`MUSIC_VIDEO_TYPE_ATV`) or an official music video
(`MUSIC_VIDEO_TYPE_OMV`), and names the title and artists. Uploads and
anything else get no reply. The reply is "🎵 <Title> — <Artist>" without a
link (the posted video already embeds), then the same row; YouTube Music is
left out of it for a `music.youtube.com` post, and with no other service
matched the bot says nothing. Plain music channels keep ignoring YouTube.

In either reply, "🎧 Mine" answers, only to the person clicking, with the track on their
service. The first click asks for the service with a select and remembers it
(`music-prefs.json` in the state directory); every answer has a
"Change service" button, whose select also offers "Forget my choice". Button
ids carry the track, so old replies keep working after a restart.

Spotify search needs a developer key that someone contributes. Without one
the row shows "Spotify ⚙", which leads to "Add key": a form for a Spotify
app's client ID and secret, checked with a client-credentials token request
and stored in `music-keys.json` (mode 0600, with who gave it), never logged
or echoed. The key is used for search only. The contributor or a server
admin (Administrator or Manage Server) gets a "Remove key" button in the
same prompt. There are no slash commands.

The service select also offers "Other service…": a form for a service name
and an optional note. The request is kept in `music-requests.json` (mode
0600: name, requester, channel, time, note) and forwarded to the hook target
as a `music-request` alarm with the requester, the channel and the name cut
to letters, digits, spaces and `.-+` (40 characters at most); the note is
never forwarded or logged. Each user may send 3 requests in 24 hours, and a
service already requested by anyone is not requested again. Without the hook
(`TALLY_BOT_HOOK_TO` and a `hook` rule) requests are only stored. Once a
requested service is supported but still needs a developer key, its
requester's next "🎧 Mine" answers, once, that it is supported and offers
"Add key".

Each service is one file, `internal/music/svc_<name>.go`, listed once in
`internal/music/registry.go`: its name, track key and link builder, its
keyless search by title and artist if any, and, for a service that needs a
developer key, the key form's fields and a client that checks and uses the
key. Keys are kept per service in `music-keys.json`, one set each, and any
service that needs one gets the same "<Name> ⚙" button, prompt, form and
removal as Spotify.

This needs the Message Content intent: turn it on in the developer portal
(Bot, Privileged Gateway Intents) before enabling, or the gateway refuses
to connect.

## Suggestions (optional, off by default)

With suggestions on, `/ping create` opens the form prefilled from the recent
chat: a group name, a one-line description, an expiry and a list of users who
might be interested. You confirm or edit everything; the model never posts and
nobody is pinged (the suggested users sit in a select, and the answer after
creating only lists them, ephemerally, without notifying anyone). To fit
Discord's five-component limit the suggested-users select replaces the slots
select, so a prefilled group has no slot limit.

```toml
[suggest]
enabled = true
messages = 25    # recent messages kept per channel, 1-100
daily_cap = 50   # model calls per UTC day; over it the plain form opens
```

On NixOS: `services.tally-bot.suggest = { enable = true; messages = 25; dailyCap = 50; };`
and put the Anthropic API key in `/etc/tally-bot/anthropic-key` (mode 0600,
root), next to the token, read from `$CREDENTIALS_DIRECTORY/anthropic-key`
(`key_file` overrides). For the user unit uncomment `TALLY_BOT_SUGGEST=1`
and create `~/.config/tally-bot/anthropic-key`.

Enable the **Message Content** privileged intent: discord.com/developers,
your application, Bot, Privileged Gateway Intents, Message Content Intent.
The bot asks for it (and Guild Messages) only when suggestions are on; with
them off it stays Guilds-only and the intent can stay off.

- Data: the bot keeps the last `messages` messages of each channel or thread in
  memory only (nothing is written to disk; a restart empties it, and the first
  create after that does one history fetch). One create sends only that
  channel's messages, each cut to 200 characters and about 1.5k tokens in all,
  to the Anthropic API in a single streamed call to `claude-haiku-5-5`. In test
  mode only the allowed channels are buffered.
- Speed: the call reuses a connection opened at startup, asks for compact JSON
  (150 output tokens at most) and returns as soon as the JSON closes. The log
  line `suggest ttft=... total=...` records each call.
- Fallback: Discord needs the modal within 3 s and nothing can follow a
  deferred answer, so the bot waits at most 2.5 s for the model and otherwise
  opens the plain form. A failure, a bad answer or the daily cap does the same.
- The chat is untrusted: the model is told to treat it as data, and its answer
  is checked (users must have spoken in the excerpt and not be bots; the
  expiry must be one of the form's choices).

## Without the NixOS module

As a systemd user service (units in `contrib/systemd-user/`):

```sh
nix build github:desocketed/tally-bot -o ~/.local/share/tally-bot  # also a GC root
mkdir -p ~/.config/systemd/user
cp contrib/systemd-user/tally-bot.* ~/.config/systemd/user/
systemctl --user daemon-reload
systemctl --user enable --now tally-bot.path tally-bot.service
loginctl enable-linger "$USER"  # keep it running after logout
```

It stays off until `~/.config/tally-bot/token` exists (mode 0600); creating
the file starts it. State lives in `~/.local/state/tally-bot/state.json`;
`~/.config/tally-bot/config.toml` is optional, as above. Rerun `nix build`
and `systemctl --user restart tally-bot` to update.

## Development

```sh
nix develop
go test ./...
go vet ./... && staticcheck ./...
```

## License

Public domain, see `LICENSE`.
