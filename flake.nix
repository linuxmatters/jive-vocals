{
  description = "Professional podcast audio pre-processor";

  inputs = {
    nixpkgs.url = "github:nixos/nixpkgs/nixos-unstable";
  };

  outputs =
    {
      self,
      nixpkgs,
      ...
    }:
    let
      supportedSystems = [
        "x86_64-linux"
        "aarch64-darwin"
        "aarch64-linux"
      ];
      forAllSystems = nixpkgs.lib.genAttrs supportedSystems;
    in
    {
      packages = forAllSystems (
        system:
        let
          pkgs = import nixpkgs { inherit system; };
          package = import ./nix/package.nix { inherit pkgs self; };
        in
        # Expose the project package under its pname and as the default package.
        pkgs.lib.optionalAttrs
          (
            builtins.pathExists ./nix/package.nix && pkgs.lib.meta.availableOn pkgs.stdenv.hostPlatform package
          )
          {
            ${package.pname} = package;
            default = package;
          }
      );
      devShells = forAllSystems (
        system:
        let
          pkgs = import nixpkgs { inherit system; };
          package = import ./nix/package.nix { inherit pkgs self; };
        in
        {
          default = pkgs.mkShell {
            # `just build` links the window as the package does, so that its file chooser finds GTK.
            JIVE_VOCALS_LDFLAGS = pkgs.lib.optionalString pkgs.stdenv.isLinux (toString package.desktopFlags);
            NIX_LDFLAGS = pkgs.lib.optionalString pkgs.stdenv.isLinux package.NIX_LDFLAGS;
            shellHook = import ./nix/hooks.nix { inherit pkgs; };
            packages =
              with pkgs;
              [
                actionlint
                curl
                ffmpeg
                gnugrep
                gcc
                go
                gocyclo
                golangci-lint
                ineffassign
                jq
                just
                mediainfo
              ]
              ++ import ./nix/loader.nix { inherit pkgs; };
          };
        }
      );
    };
}
