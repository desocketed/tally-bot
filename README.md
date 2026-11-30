# ping-groups

A Discord bot for short-lived ping groups. `/ping create` opens a form (name,
description, duration, slots); the bot makes a mentionable role with no
permissions and posts a card with Join, Leave, Ping now, End and a reminder
select. When the group ends the role is deleted and the card greys out.

- Durations: 1h, 3h, tonight (02:00 America/New_York), 24h or custom (15m to 72h).
- End: the creator, or anyone with Manage Messages.
- Creation is refused once a server has 240 roles (Discord caps at 250).
- Gateway intent: Guilds only. Permissions: View Channel, Send Messages,
  Manage Roles (`268438528`). The bot's role must sit above the group roles.

## Setup

1. Create an application at discord.com/developers, add a bot, copy its token.
   Leave the privileged intents off.
2. Invite it:
   `https://discord.com/oauth2/authorize?client_id=<APP_ID>&scope=bot+applications.commands&permissions=268438528`

## NixOS

```nix
{
  inputs.ping-groups.url = "github:desocketed/ping-groups";
  # in a module:
  imports = [ inputs.ping-groups.nixosModules.default ];
  services.ping-groups.enable = true;
}
```

The service stays off until `/etc/ping-groups/token` exists (mode 0600, root);
creating the file starts it. State lives in `/var/lib/ping-groups/state.json`.
An optional `/etc/ping-groups/config.toml` takes `log_level`, `token_file`,
`data_path` and `allowed_channels` (see Test mode).

## Test mode

`allowed_channels` limits the bot to the listed channel or thread IDs; empty
(the default) means everywhere. Slash commands, buttons and modals anywhere
else get an ephemeral "only available in the test thread" answer and change
nothing. Groups are only created, and their cards posted, where the command
ran, so they stay inside the list.

```toml
allowed_channels = ["123456789012345678"]
```

On NixOS set `services.ping-groups.allowedChannels = [ "..." ];` instead; for
the user unit set `PING_GROUPS_ALLOWED_CHANNELS=id1,id2` (an `Environment=`
line). Restart the bot afterwards.

To get a thread ID: Discord Settings, Advanced, enable Developer Mode; then
right-click the thread, Copy Thread ID. Commands are global slash commands and
work in threads without extra intents; the bot needs View Channel and Send
Messages in Threads there, and public threads need nothing else.

## Without the NixOS module

As a systemd user service (units in `contrib/systemd-user/`):

```sh
nix build github:desocketed/ping-groups -o ~/.local/share/ping-groups  # also a GC root
mkdir -p ~/.config/systemd/user
cp contrib/systemd-user/ping-groups.* ~/.config/systemd/user/
systemctl --user daemon-reload
systemctl --user enable --now ping-groups.path ping-groups.service
loginctl enable-linger "$USER"  # keep it running after logout
```

It stays off until `~/.config/ping-groups/token` exists (mode 0600); creating
the file starts it. State lives in `~/.local/state/ping-groups/state.json`;
`~/.config/ping-groups/config.toml` is optional, as above. Rerun `nix build`
and `systemctl --user restart ping-groups` to update.

## Development

```sh
nix develop
go test ./...
go vet ./... && staticcheck ./...
```

## License

Public domain, see `LICENSE`.
