{
  description = "ironscripture dev shells";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs =
    { nixpkgs, ... }:
    let
      inherit (nixpkgs) lib;
      forAllSystems = lib.genAttrs [
        "x86_64-linux"
        "aarch64-linux"
        "aarch64-darwin"
      ];
    in
    {
      devShells = forAllSystems (
        system:
        let
          pkgs = import nixpkgs {
            inherit system;
            config.allowUnfreePredicate =
              pkg:
              builtins.elem (lib.getName pkg) [
                "packer"
                "terraform"
              ];
          };
        in
        {
          default = pkgs.mkShell {
            packages = with pkgs; [
              go_1_27
              go-tools # staticcheck
              goose
              gotestsum
            ];
          };

          # Image builds and deploys: nix develop .#infra
          infra = pkgs.mkShell {
            packages = with pkgs; [
              ansible
              kamal
              packer
              terraform
            ];
          };
        }
      );
    };
}
