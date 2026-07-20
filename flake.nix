{
  description = "SpeisePlan — a fast, mobile-only weekly meal planner";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs = { self, nixpkgs, flake-utils }:
    flake-utils.lib.eachDefaultSystem (system:
      let
        pkgs = import nixpkgs { inherit system; };
      in {
        devShells.default = pkgs.mkShell {
          packages = with pkgs; [
            go        # 1.24+ on nixos-unstable
            templ     # templ generate
            sqlc      # type-safe queries (Milestone 2+)
            goose     # migrations (Milestone 2+)
            just       # task runner
            goreleaser # cross-platform release builds
            sqlite     # sqlite3 CLI for poking at the db
          ];

          shellHook = ''
            echo "SpeisePlan devshell — go $(go version | awk '{print $3}'), templ, sqlc, goose, just"
          '';
        };
      });
}
