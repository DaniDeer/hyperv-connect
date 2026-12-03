{
  description = "hyperv-connect development environment";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-26.05";
  };

  outputs =
    { nixpkgs, ... }:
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
        pkgs: with pkgs; [
          # Go development
          go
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
