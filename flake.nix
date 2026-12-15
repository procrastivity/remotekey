{
  description = "remotekey — development shell for the Go remote identity library";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs = { nixpkgs, flake-utils, ... }:
    flake-utils.lib.eachDefaultSystem (system:
      let
        pkgs = import nixpkgs { inherit system; };
      in
      {
        # This is a source-only Go library. There are deliberately no
        # buildGoModule package outputs and no binary release artifacts.
        devShells.default = pkgs.mkShell {
          name = "remotekey";
          packages = with pkgs; [
            bash
            git
            git-cliff
            gnumake
            go
            pre-commit
            shellcheck
          ];

          shellHook = ''
            echo "remotekey dev shell — run 'make check', or 'make hooks' to install hooks."
          '';
        };
      });
}
