self:
{
  config,
  lib,
  pkgs,
  ...
}:
let
  cfg = config.services.tally-bot;
  tokenFile = "/etc/tally-bot/token";
  keyFile = "/etc/tally-bot/anthropic-key";
in
{
  imports = [
    (lib.mkRenamedOptionModule [ "services" "ping-groups" ] [ "services" "tally-bot" ])
  ];

  options.services.tally-bot = {
    enable = lib.mkEnableOption "the Tally Discord bot";
    package = lib.mkOption {
      type = lib.types.package;
      default = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
      description = "The tally-bot package.";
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
    rulesFile = lib.mkOption {
      type = lib.types.path;
      example = "/etc/tally-bot/rules.toml";
      description = "Rules file saying which module is on where (see the README); without rules every module is off.";
    };
    command = lib.mkOption {
      type = lib.types.strMatching "[a-z0-9_-]+( [a-z0-9_-]+)?";
      default = "ping";
      example = "name group";
      description = "Slash command name; two words register the first with the second as a subcommand group.";
    };
    music.enable = lib.mkEnableOption "replies with the official YouTube video for music links where the rules turn music on (needs the Message Content intent)";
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
    systemd.paths.tally-bot = {
      wantedBy = [ "multi-user.target" ];
      pathConfig.PathExists = tokenFile;
    };

    systemd.services.tally-bot = {
      description = "Tally Discord bot";
      after = [ "network-online.target" ];
      wants = [ "network-online.target" ];
      wantedBy = [ "multi-user.target" ];
      unitConfig.ConditionPathExists = tokenFile;
      serviceConfig = {
        ExecStart = "${lib.getExe cfg.package} -config /etc/tally-bot/config.toml";
        Environment = [
          "TALLY_BOT_LOG_LEVEL=${cfg.logLevel}"
          "TALLY_BOT_COMMAND=${cfg.command}"
          "TALLY_BOT_RULES=${cfg.rulesFile}"
        ]
        ++ lib.optionals cfg.music.enable [
          "TALLY_BOT_MUSIC=1"
        ]
        ++ lib.optionals cfg.suggest.enable [
          "TALLY_BOT_SUGGEST=1"
          "TALLY_BOT_SUGGEST_MESSAGES=${toString cfg.suggest.messages}"
          "TALLY_BOT_SUGGEST_DAILY_CAP=${toString cfg.suggest.dailyCap}"
        ];
        LoadCredential = [
          "token:${tokenFile}"
        ]
        ++ lib.optional cfg.suggest.enable "anthropic-key:${keyFile}";
        DynamicUser = true;
        StateDirectory = "tally-bot";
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
