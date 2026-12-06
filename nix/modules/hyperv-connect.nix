{
  config,
  lib,
  pkgs,
  ...
}:

let
  cfg = config.services.hyperv-connect;
  interfaceName = cfg.interface.name;
  networkName = "20-hyperv-connect-${interfaceName}";
in
{
  options.services.hyperv-connect = {
    enable = lib.mkEnableOption "Hyper-V Connect guest integration";

    package = lib.mkOption {
      type = lib.types.package;
      default = pkgs.callPackage ../packages/gvforwarder.nix { };
      defaultText = lib.literalExpression ''
        pkgs.callPackage ../packages/gvforwarder.nix { }
      '';
      description = ''
        Guest forwarder package providing the Hyper-V socket
        transport and persistent TAP support.
      '';
    };

    interface = {
      name = lib.mkOption {
        type = lib.types.strMatching "[a-zA-Z0-9_-]{1,15}";
        default = "hvconnect0";
        description = "Name of the persistent guest TAP interface.";
      };

      macAddress = lib.mkOption {
        type = lib.types.strMatching "([0-9a-fA-F]{2}:){5}[0-9a-fA-F]{2}";
        default = "5a:94:ef:e4:0c:ee";
        description = ''
          MAC address assigned to the guest TAP interface.
        '';
      };

      mtu = lib.mkOption {
        type = lib.types.ints.between 576 1500;
        default = 1500;
        description = ''
          Maximum transmission unit of the guest TAP interface.
          Values above 1500 are outside the validated transport scope.
        '';
      };

      useDHCP = lib.mkOption {
        type = lib.types.bool;
        default = true;
        description = ''
          Enable native IPv4 DHCP configuration for the
          guest TAP interface.
        '';
      };

      routeMetric = lib.mkOption {
        type = lib.types.ints.unsigned;
        default = 100;
        description = ''
          Route metric assigned to routes received through DHCP.
        '';
      };
    };
  };

  config = lib.mkIf cfg.enable {
    assertions = [
      {
        assertion = config.systemd.network.enable;
        message = ''
          Hyper-V Connect requires systemd-networkd.
          Enable systemd.network.enable in the guest configuration.
        '';
      }
      {
        assertion = !config.networking.dhcpcd.enable;
        message = ''
          The initial Hyper-V Connect networkd integration
          requires dhcpcd to be disabled.
        '';
      }
      {
        assertion = !config.networking.networkmanager.enable;
        message = ''
          NetworkManager integration is not yet supported by
          the Hyper-V Connect guest module.
        '';
      }
    ];

    environment.systemPackages = [
      cfg.package
    ];

    boot.kernelModules = [
      "tun"
      "hv_sock"
    ];

    systemd.network.netdevs.${networkName} = {
      netdevConfig = {
        Name = interfaceName;
        Kind = "tap";
      };

      tapConfig = {
        User = "root";
        Group = "root";
      };
    };

    systemd.network.networks.${networkName} = {
      matchConfig = {
        Name = interfaceName;
      };

      linkConfig = {
        MACAddress = cfg.interface.macAddress;
        MTUBytes = toString cfg.interface.mtu;
        RequiredForOnline = "no";
      };

      networkConfig = {
        DHCP = if cfg.interface.useDHCP then "ipv4" else "no";
        IPv6AcceptRA = false;
        LinkLocalAddressing = "no";
        ConfigureWithoutCarrier = false;
        IgnoreCarrierLoss = false;
      };

      dhcpV4Config = lib.mkIf cfg.interface.useDHCP {
        ClientIdentifier = "mac";
        RouteMetric = cfg.interface.routeMetric;
        UseDNS = true;
        UseRoutes = true;
        UseGateway = true;
      };
    };
  };
}
