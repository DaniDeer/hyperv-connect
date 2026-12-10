{
  description = "hyperv-connect development environment";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-26.05";

    # Temporary Go security update until nixos-26.05
    # provides the fixed version for GO-2026-6859.
    nixpkgs-go.url = "github:NixOS/nixpkgs/0239e8531fa85b5e6c75eb4bac462c20a9aae230";
  };

  outputs =
    {
      self,
      nixpkgs,
      nixpkgs-go,
      ...
    }:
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

      # Canonical guest package with the pinned security compiler.
      mkGuestForwarder =
        pkgs:
        let
          goPkgs = import nixpkgs-go {
            inherit (pkgs.stdenv.hostPlatform) system;
          };
        in
        pkgs.callPackage ./nix/packages/gvforwarder.nix {
          buildGoModule = goPkgs.buildGo126Module;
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
        hyperv-connect =
          { lib, pkgs, ... }:
          {
            imports = [ ./nix/modules/hyperv-connect.nix ];

            services.hyperv-connect.package =
              lib.mkDefault
                self.packages.${pkgs.stdenv.hostPlatform.system}.gvforwarder;
          };
      };

      checks = forAllSystems (
        system:
        let
          pkgs = mkPkgs system;
        in
        {
          guest-network-evaluation = import ./nix/tests/guest-network-evaluation.nix {
            inherit nixpkgs system;

            guestModule = self.nixosModules.hyperv-connect;
          };

          guest-forwarder-cli = import ./nix/tests/guest-forwarder-cli.nix {
            inherit pkgs;

            gvforwarder = self.packages.${system}.gvforwarder;

            goCompiler =
              (import nixpkgs-go {
                inherit system;
              }).go_1_26;
          };

          tap-readiness = import ./nix/tests/tap-readiness.nix {
            inherit pkgs;
          };

          guest-service-evaluation = import ./nix/tests/guest-service-evaluation.nix {
            inherit nixpkgs system;

            guestModule = self.nixosModules.hyperv-connect;

            canonicalForwarder = self.packages.${system}.gvforwarder;
          };
        }
      );

      packages = forAllSystems (
        system:
        let
          pkgs = mkPkgs system;
        in
        {
          gvforwarder = mkGuestForwarder pkgs;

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
