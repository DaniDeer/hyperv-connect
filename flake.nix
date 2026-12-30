{
  description = "hyperv-connect development environment";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-26.05";

    # Shared temporary Go security pin until nixos-26.05
    # provides the required security-fixed compiler.
    nixpkgs-go.url = "github:NixOS/nixpkgs/636b276fe867bd538c548cac5d203a61246a4fd9";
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

      mkDocs =
        system:
        let
          pkgs = mkPkgs system;
          goPkgs = import nixpkgs-go { inherit system; };
          mermaidRuntime = pkgs.callPackage ./nix/mermaid-runtime.nix { };
        in
        {
          zensical = goPkgs.callPackage ./nix/zensical.nix { inherit mermaidRuntime; };
          mermaid-runtime = mermaidRuntime;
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
          just

          # Development maintenance
          coreutils

          # Quality assurance
          python3
          powershell
          markdownlint-cli2
          lychee
          actionlint
          shellcheck
          shfmt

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

          inherit (mkDocs system) zensical mermaid-runtime;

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
          docs = pkgs.mkShell {
            packages = toolchainPackages pkgs ++ [ (mkDocs system).zensical ];

            env.GOTOOLCHAIN = "local";
          };

          security = pkgs.mkShell {
            packages = [
              (import nixpkgs-go {
                inherit system;
              }).go_1_26
              pkgs.govulncheck
            ];

            env.GOTOOLCHAIN = "local";
          };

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
