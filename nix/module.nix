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
          "PING_GROUPS_ALLOWED_CHANNELS=${lib.concatStringsSep "," cfg.allowedChannels}"
        ];
        LoadCredential = [ "token:${tokenFile}" ];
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
