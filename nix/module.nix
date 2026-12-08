self:
{
  config,
  lib,
  pkgs,
  ...
}:
let
  cfg = config.services.ping-groups;
  tokenFile = "/etc/ping-groups/token";
  keyFile = "/etc/ping-groups/anthropic-key";
in
{
  options.services.ping-groups = {
    enable = lib.mkEnableOption "the ping groups Discord bot";
    package = lib.mkOption {
      type = lib.types.package;
      default = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
      description = "The ping-groups package.";
    };
    logLevel = lib.mkOption {
      type = lib.types.enum [
        "debug"
        "info"
        "warn"
        "error"
      ];
      default = "info";
      description = "Log level.";
    };
    allowedChannels = lib.mkOption {
      type = lib.types.listOf lib.types.str;
      default = [ ];
      example = [ "123456789012345678" ];
      description = "Channel or thread IDs the bot is limited to (test mode); empty means everywhere.";
    };
    musicChannels = lib.mkOption {
      type = lib.types.listOf lib.types.str;
      default = [ ];
      example = [ "123456789012345678" ];
      description = "Channel or thread IDs where music links are answered; empty means nowhere.";
    };
    musicBetaChannels = lib.mkOption {
      type = lib.types.listOf lib.types.str;
      default = [ ];
      example = [ "123456789012345678" ];
      description = "Channel or thread IDs that get the v2 music reply and buttons; they count as music channels.";
    };
    command = lib.mkOption {
      type = lib.types.strMatching "[a-z0-9_-]+( [a-z0-9_-]+)?";
      default = "ping";
      example = "name group";
      description = "Slash command name; two words register the first with the second as a subcommand group.";
    };
    music.enable = lib.mkEnableOption "replies with the official YouTube video for music links in musicChannels (needs the Message Content intent)";
    suggest = {
      enable = lib.mkEnableOption "model-suggested defaults in the create modal (needs the Message Content intent and ${keyFile})";
      messages = lib.mkOption {
        type = lib.types.ints.between 1 100;
        default = 25;
        description = "How many recent messages of the channel the model reads.";
      };
      dailyCap = lib.mkOption {
        type = lib.types.ints.positive;
        default = 50;
        description = "Model calls per UTC day.";
      };
    };
  };

  config = lib.mkIf cfg.enable {
    # The bot only runs once the token exists; dropping it in starts it.
    systemd.paths.ping-groups = {
      wantedBy = [ "multi-user.target" ];
      pathConfig.PathExists = tokenFile;
    };

    systemd.services.ping-groups = {
      description = "Ping groups Discord bot";
      after = [ "network-online.target" ];
      wants = [ "network-online.target" ];
      wantedBy = [ "multi-user.target" ];
      unitConfig.ConditionPathExists = tokenFile;
      serviceConfig = {
        ExecStart = "${lib.getExe cfg.package} -config /etc/ping-groups/config.toml";
        Environment = [
          "PING_GROUPS_LOG_LEVEL=${cfg.logLevel}"
          "PING_GROUPS_COMMAND=${cfg.command}"
          "PING_GROUPS_ALLOWED_CHANNELS=${lib.concatStringsSep "," cfg.allowedChannels}"
        ]
        ++ lib.optionals cfg.music.enable [
          "PING_GROUPS_MUSIC=1"
          "PING_GROUPS_MUSIC_CHANNELS=${lib.concatStringsSep "," cfg.musicChannels}"
          "PING_GROUPS_MUSIC_BETA_CHANNELS=${lib.concatStringsSep "," cfg.musicBetaChannels}"
        ]
        ++ lib.optionals cfg.suggest.enable [
          "PING_GROUPS_SUGGEST=1"
          "PING_GROUPS_SUGGEST_MESSAGES=${toString cfg.suggest.messages}"
          "PING_GROUPS_SUGGEST_DAILY_CAP=${toString cfg.suggest.dailyCap}"
        ];
        LoadCredential = [
          "token:${tokenFile}"
        ]
        ++ lib.optional cfg.suggest.enable "anthropic-key:${keyFile}";
        DynamicUser = true;
        StateDirectory = "ping-groups";
        Restart = "on-failure";
        RestartSec = 10;

        CapabilityBoundingSet = "";
        DevicePolicy = "closed";
        LockPersonality = true;
        MemoryDenyWriteExecute = true;
        NoNewPrivileges = true;
        PrivateDevices = true;
        PrivateTmp = true;
        PrivateUsers = true;
        ProcSubset = "pid";
        ProtectClock = true;
        ProtectControlGroups = true;
        ProtectHome = true;
        ProtectHostname = true;
        ProtectKernelLogs = true;
        ProtectKernelModules = true;
        ProtectKernelTunables = true;
        ProtectProc = "invisible";
        ProtectSystem = "strict";
        RestrictAddressFamilies = [
          "AF_INET"
          "AF_INET6"
        ];
        RestrictNamespaces = true;
        RestrictRealtime = true;
        RestrictSUIDSGID = true;
        SystemCallArchitectures = "native";
        SystemCallFilter = [
          "@system-service"
          "~@privileged"
          "~@resources"
        ];
        UMask = "0077";
      };
    };
  };
}
