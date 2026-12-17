{
  nixpkgs,
  system,
  guestModule,
  canonicalForwarder,
}:

let
  pkgs = import nixpkgs {
    inherit system;
  };

  lib = nixpkgs.lib;

  mkSystem =
    extraModule:
    lib.nixosSystem {
      inherit system;

      modules = [
        guestModule

        {
          system.stateVersion = "26.05";

          boot.isContainer = true;

          networking = {
            useNetworkd = true;
            useDHCP = false;
            useHostResolvConf = false;
            dhcpcd.enable = false;
            networkmanager.enable = false;
          };

          systemd.network.enable = true;

          services.resolved.enable = true;
        }

        extraModule
      ];
    };

  disabled = mkSystem { };

  manual = mkSystem {
    services.hyperv-connect.enable = true;
  };

  managed = mkSystem {
    services.hyperv-connect = {
      enable = true;
      forwarder.enable = true;
    };
  };

  customized = mkSystem {
    services.hyperv-connect = {
      enable = true;

      interface = {
        name = "hvtest0";
        macAddress = "02:00:00:00:00:42";
        mtu = 1400;
        useDHCP = false;
      };

      forwarder = {
        enable = true;
        endpoint = "vsock://2:2048/connect";
        restartSec = 10;
        tapReadyTimeoutSec = 60;
      };
    };
  };

  managedWithoutIntegration = mkSystem {
    services.hyperv-connect.forwarder.enable = true;
  };

  overrideForwarder = pkgs.writeShellScriptBin "gvforwarder" ''
    exit 0
  '';

  overridden = mkSystem {
    services.hyperv-connect = {
      enable = true;
      package = overrideForwarder;
      forwarder.enable = true;
    };
  };

  managedService = managed.config.systemd.services.hyperv-connect;

  customService = customized.config.systemd.services.hyperv-connect;

  managedConfig = managedService.serviceConfig;

  customConfig = customService.serviceConfig;

  forwarder = managed.config.services.hyperv-connect.package;

  customForwarder = customized.config.services.hyperv-connect.package;

  tapReadiness = pkgs.callPackage ../packages/tap-readiness.nix { };

  hasService = configuration: builtins.hasAttr "hyperv-connect" configuration.config.systemd.services;

  checks = {
    # Backward compatibility.

    forwarder-disabled-by-default = !disabled.config.services.hyperv-connect.forwarder.enable;

    disabled-service-absent = !hasService disabled;

    manual-mode-service-absent = !hasService manual;

    disabled-integration-service-absent = !hasService managedWithoutIntegration;

    managed-without-integration-rejected = lib.any (
      entry:
      !entry.assertion
      && lib.hasInfix "Managed Hyper-V Connect forwarder operation requires" entry.message
    ) managedWithoutIntegration.config.assertions;

    managed-service-present = hasService managed;

    # Canonical package integration.

    canonical-package-selected = forwarder.drvPath == canonicalForwarder.drvPath;

    customized-configuration-preserves-package = customForwarder.drvPath == canonicalForwarder.drvPath;

    explicit-package-override-supported =
      overridden.config.services.hyperv-connect.package.drvPath == overrideForwarder.drvPath
      && lib.hasInfix (builtins.unsafeDiscardStringContext "${overrideForwarder}/bin/gvforwarder") overridden.config.systemd.services.hyperv-connect.serviceConfig.ExecStart;

    # Service activation and dependencies.

    service-wanted-by-multi-user = builtins.elem "multi-user.target" managedService.wantedBy;

    service-after-networkd = builtins.elem "systemd-networkd.service" managedService.after;

    service-requires-networkd = builtins.elem "systemd-networkd.service" managedService.requires;

    service-independent-of-network-online =
      !(builtins.elem "network-online.target" (
        managedService.after ++ managedService.requires ++ managedService.wants
      ));

    service-type-exec = managedConfig.Type == "exec";

    # Exact executable and argument configuration.

    default-forwarder-command =
      managedConfig.ExecStart == lib.escapeShellArgs [
        "${forwarder}/bin/gvforwarder"
        "-iface"
        "hvconnect0"
        "-mtu"
        "1500"
        "-persist"
        "-preexisting"
        "-stop-if-exist="
        "-url"
        "vsock://2:1024/connect"
      ];

    custom-forwarder-command =
      customConfig.ExecStart == lib.escapeShellArgs [
        "${customForwarder}/bin/gvforwarder"
        "-iface"
        "hvtest0"
        "-mtu"
        "1400"
        "-persist"
        "-preexisting"
        "-stop-if-exist="
        "-url"
        "vsock://2:2048/connect"
      ];

    default-readiness-command =
      managedConfig.ExecStartPre == lib.escapeShellArgs [
        "${tapReadiness}/bin/hyperv-connect-tap-ready"
        "hvconnect0"
        "5a:94:ef:e4:0c:ee"
        "1500"
        "30"
      ];

    custom-readiness-command =
      customConfig.ExecStartPre == lib.escapeShellArgs [
        "${tapReadiness}/bin/hyperv-connect-tap-ready"
        "hvtest0"
        "02:00:00:00:00:42"
        "1400"
        "60"
      ];

    # Process lifecycle.

    automatic-process-restart = managedConfig.Restart == "always";

    default-restart-delay = toString managedConfig.RestartSec == "5";

    custom-restart-delay = toString customConfig.RestartSec == "10";

    restart-rate-limit-disabled = toString managedService.unitConfig.StartLimitIntervalSec == "0";

    default-start-timeout = toString managedConfig.TimeoutStartSec == "35";

    custom-start-timeout = toString customConfig.TimeoutStartSec == "65";

    stop-timeout = toString managedConfig.TimeoutStopSec == "10";

    kill-control-group = managedConfig.KillMode == "control-group";

    termination-signal = managedConfig.KillSignal == "SIGTERM";

    no-explicit-stop-command = !(managedConfig ? ExecStop);

    no-post-stop-network-cleanup = !(managedConfig ? ExecStopPost);

    # Service identity and capabilities.

    service-user-root = managedConfig.User == "root";

    service-group-root = managedConfig.Group == "root";

    no-new-privileges = managedConfig.NoNewPrivileges;

    restricted-capability-bounding-set = managedConfig.CapabilityBoundingSet == [ "CAP_NET_ADMIN" ];

    restricted-ambient-capabilities = managedConfig.AmbientCapabilities == [ "CAP_NET_ADMIN" ];

    # Preserve native network management.

    managed-persistent-tap =
      managed.config.systemd.network.netdevs."20-hyperv-connect-hvconnect0".netdevConfig.Kind == "tap";

    managed-native-dhcp =
      managed.config.systemd.network.networks."20-hyperv-connect-hvconnect0".networkConfig.DHCP == "ipv4";

    managed-boot-independent-of-carrier =
      managed.config.systemd.network.networks."20-hyperv-connect-hvconnect0".linkConfig.RequiredForOnline
      == "no";

    custom-dhcp-disabled =
      customized.config.systemd.network.networks."20-hyperv-connect-hvtest0".networkConfig.DHCP == "no";

    # Complete system evaluation.

    managed-system-evaluation = builtins.isString managed.config.system.build.toplevel.drvPath;

    custom-system-evaluation = builtins.isString customized.config.system.build.toplevel.drvPath;
  };

  failedChecks = builtins.attrNames (lib.filterAttrs (_: result: !result) checks);

  report = builtins.concatStringsSep "\n" (
    lib.mapAttrsToList (name: result: "${if result then "PASS" else "FAIL"}: ${name}") checks
  );

in

assert lib.assertMsg (failedChecks == [ ]) ''
  Hyper-V Connect guest service evaluation failed:

  ${builtins.concatStringsSep "\n" failedChecks}
'';

pkgs.runCommand "hyperv-connect-guest-service-evaluation" { } ''
  mkdir -p "$out"

  cat > "$out/report.txt" <<'EOF_REPORT'
  ${report}
  EOF_REPORT

  cat "$out/report.txt"

  echo "${toString (builtins.length (builtins.attrNames checks))} checks passed."
''
