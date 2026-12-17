{
  nixpkgs,
  system,
  guestModule,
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

  enabled = mkSystem {
    services.hyperv-connect.enable = true;
  };

  customized = mkSystem {
    services.hyperv-connect = {
      enable = true;

      interface = {
        name = "hvtest0";
        macAddress = "02:00:00:00:00:42";
        mtu = 1400;
        routeMetric = 250;
      };
    };
  };

  withoutDHCP = mkSystem {
    services.hyperv-connect = {
      enable = true;
      interface.useDHCP = false;
    };
  };

  invalidBackend = mkSystem {
    systemd.network.enable = lib.mkForce false;

    services.hyperv-connect.enable = true;
  };

  invalidDHCPBackend = mkSystem {
    networking.dhcpcd.enable = lib.mkForce true;

    services.hyperv-connect.enable = true;
  };

  defaultName = "20-hyperv-connect-hvconnect0";
  customName = "20-hyperv-connect-hvtest0";

  defaultNetdev = enabled.config.systemd.network.netdevs.${defaultName};

  defaultNetwork = enabled.config.systemd.network.networks.${defaultName};

  customNetdev = customized.config.systemd.network.netdevs.${customName};

  customNetwork = customized.config.systemd.network.networks.${customName};

  noDHCPNetwork = withoutDHCP.config.systemd.network.networks.${defaultName};

  hasFailedAssertion =
    configuration: message:
    lib.any (
      entry: !entry.assertion && lib.hasInfix message entry.message
    ) configuration.config.assertions;

  checks = {
    module-disabled-by-default = !disabled.config.services.hyperv-connect.enable;

    disabled-netdev-absent = !(builtins.hasAttr defaultName disabled.config.systemd.network.netdevs);

    disabled-network-absent = !(builtins.hasAttr defaultName disabled.config.systemd.network.networks);

    default-interface-name = defaultNetdev.netdevConfig.Name == "hvconnect0";

    default-interface-kind = defaultNetdev.netdevConfig.Kind == "tap";

    default-interface-owner = defaultNetdev.tapConfig.User == "root";

    default-interface-group = defaultNetdev.tapConfig.Group == "root";

    default-interface-match = defaultNetwork.matchConfig.Name == "hvconnect0";

    default-mac-address = defaultNetwork.linkConfig.MACAddress == "5a:94:ef:e4:0c:ee";

    default-mtu = toString defaultNetwork.linkConfig.MTUBytes == "1500";

    boot-independent-of-carrier = defaultNetwork.linkConfig.RequiredForOnline == "no";

    default-ipv4-dhcp = defaultNetwork.networkConfig.DHCP == "ipv4";

    dhcp-client-identity = defaultNetwork.dhcpV4Config.ClientIdentifier == "mac";

    default-route-metric = defaultNetwork.dhcpV4Config.RouteMetric == 100;

    dhcp-dns-enabled = defaultNetwork.dhcpV4Config.UseDNS;

    dhcp-routes-enabled = defaultNetwork.dhcpV4Config.UseRoutes;

    dhcp-gateway-enabled = defaultNetwork.dhcpV4Config.UseGateway;

    ipv6-router-advertisements-disabled = !defaultNetwork.networkConfig.IPv6AcceptRA;

    link-local-addressing-disabled = defaultNetwork.networkConfig.LinkLocalAddressing == "no";

    carrier-required = !defaultNetwork.networkConfig.ConfigureWithoutCarrier;

    carrier-loss-respected = !defaultNetwork.networkConfig.IgnoreCarrierLoss;

    custom-interface-name = customNetdev.netdevConfig.Name == "hvtest0";

    custom-interface-match = customNetwork.matchConfig.Name == "hvtest0";

    custom-mac-address = customNetwork.linkConfig.MACAddress == "02:00:00:00:00:42";

    custom-mtu = toString customNetwork.linkConfig.MTUBytes == "1400";

    custom-route-metric = customNetwork.dhcpV4Config.RouteMetric == 250;

    dhcp-can-be-disabled = noDHCPNetwork.networkConfig.DHCP == "no";

    networkd-required = hasFailedAssertion invalidBackend "Hyper-V Connect requires systemd-networkd";

    conflicting-dhcp-backend-rejected = hasFailedAssertion invalidDHCPBackend "requires dhcpcd to be disabled";

    full-system-evaluation = builtins.isString enabled.config.system.build.toplevel.drvPath;
  };

  failedChecks = builtins.attrNames (lib.filterAttrs (_: result: !result) checks);

  report = builtins.concatStringsSep "\n" (
    lib.mapAttrsToList (name: result: "${if result then "PASS" else "FAIL"}: ${name}") checks
  );

in

assert lib.assertMsg (failedChecks == [ ]) ''
  Hyper-V Connect guest module evaluation failed:

  ${builtins.concatStringsSep "\n" failedChecks}
'';

pkgs.runCommand "hyperv-connect-guest-network-evaluation" { } ''
  mkdir -p "$out"

  cat > "$out/report.txt" <<'EOF'
  ${report}
  EOF

  cat "$out/report.txt"

  echo "${toString (builtins.length (builtins.attrNames checks))} checks passed."
''
