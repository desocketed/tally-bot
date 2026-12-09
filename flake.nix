{
  description = "Discord bot with ping groups, music and mention-hook modules";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs =
    { self, nixpkgs }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
      ];
      forAll = f: nixpkgs.lib.genAttrs systems (s: f nixpkgs.legacyPackages.${s});
    in
    {
      packages = forAll (pkgs: {
        default = pkgs.buildGoModule {
          pname = "tally-bot";
          version = "0.1.0";
          src = self;
          vendorHash = "sha256-7/lyX9W5Tkold1yVMu9UNN0owZjc8XPwxZcIM1F9ou8=";
          env.CGO_ENABLED = 0;
          meta.mainProgram = "tally-bot";
        };
      });

      devShells = forAll (pkgs: {
        default = pkgs.mkShell {
          packages = [
            pkgs.go
            pkgs.gopls
            pkgs.go-tools
          ];
        };
      });

      nixosModules.default = import ./nix/module.nix self;

      formatter = forAll (pkgs: pkgs.nixfmt);
    };
}
