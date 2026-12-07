{
  description = "hyperv-connect development environment";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-26.05";

    # Temporary Go security update until nixos-26.05
    # provides the fixed version for GO-2026-6859.
    nixpkgs-go.url = "github:NixOS/nixpkgs/0239e8531fa85b5e6c75eb4bac462c20a9aae230";
  };

  outputs =
    { nixpkgs, nixpkgs-go, ... }:
    let
      supportedSystems = [
        "x86_64-linux"
        "aarch64-linux"
      ];

      forAllSystems = nixpkgs.lib.genAttrs supportedSystems;

      mkPkgs =
        system:
        import nixpkgs {
          inherit system;
        };

      toolchainPackages =
        pkgs:
        let
          goPkgs = import nixpkgs-go {
            inherit (pkgs.stdenv.hostPlatform) system;
          };
        in
        with pkgs;
        [
          # Go development
          goPkgs.go_1_26
          gopls
          delve
          golangci-lint
          gotools
          govulncheck

          # Nix development
          nixfmt
          nil

          # Repository management
          git
          git-lfs
          gh
          jq

          # Quality assurance
          markdownlint-cli2
          lychee
          actionlint
          shellcheck
          shfmt

          # Documentation
          zensical
        ];
    in
    {
      nixosModules = {
        hyperv-connect = import ./nix/modules/hyperv-connect.nix;
      };

      checks = forAllSystems (
        system:
        let
          pkgs = mkPkgs system;
        in
        {
          guest-network-evaluation = import ./nix/tests/guest-network-evaluation.nix {
            inherit nixpkgs system;

            guestModule = import ./nix/modules/hyperv-connect.nix;
          };

          guest-forwarder-cli = import ./nix/tests/guest-forwarder-cli.nix {
            inherit pkgs;

            gvforwarder = pkgs.callPackage ./nix/packages/gvforwarder.nix { };
          };

          tap-readiness = import ./nix/tests/tap-readiness.nix {
            inherit pkgs;
          };

          guest-service-evaluation = import ./nix/tests/guest-service-evaluation.nix {
            inherit nixpkgs system;

            guestModule = import ./nix/modules/hyperv-connect.nix;
          };
        }
      );

      packages = forAllSystems (
        system:
        let
          pkgs = mkPkgs system;
        in
        {
          gvforwarder = pkgs.callPackage ./nix/packages/gvforwarder.nix { };

          toolchain = pkgs.buildEnv {
            name = "hyperv-connect-toolchain";
            paths = toolchainPackages pkgs;
            pathsToLink = [ "/bin" ];
          };
        }
      );

      devShells = forAllSystems (
        system:
        let
          pkgs = mkPkgs system;
        in
        {
          default = pkgs.mkShell {
            packages = toolchainPackages pkgs;

            env = {
              GOTOOLCHAIN = "local";
            };

            shellHook = ''
              echo "hyperv-connect development environment"
              echo "Go: $(go version)"
              echo "Nix: $(nix --version)"
            '';
          };
        }
      );
    };
}
