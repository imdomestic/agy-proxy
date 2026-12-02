{
  description = "Antigravity subscription gateway with Gemini and opt-in OpenAI-compatible APIs";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-26.05";

  outputs = {
    self,
    nixpkgs,
    ...
  }: let
    systems = ["x86_64-linux" "aarch64-linux" "x86_64-darwin" "aarch64-darwin"];
    forAllSystems = nixpkgs.lib.genAttrs systems;
    packageFor = pkgs: pkgs.callPackage ./pkgs/agy-proxy {};
    agyModule = import ./nixos/agy-proxy.nix;
  in {
    packages = forAllSystems (system: let
      package = packageFor nixpkgs.legacyPackages.${system};
    in {
      agy-proxy = package;
      default = package;
    });

    overlays.default = final: _prev: {
      agy-proxy = packageFor final;
    };

    nixosModules = {
      agy-proxy = agyModule;
      default = agyModule;
    };

    devShells = forAllSystems (system: let
      pkgs = nixpkgs.legacyPackages.${system};
    in {
      default = pkgs.mkShell {
        packages = [pkgs.go pkgs.alejandra];
      };
    });

    checks = forAllSystems (system: {
      agy-proxy = self.packages.${system}.agy-proxy;
    });

    formatter = forAllSystems (system: nixpkgs.legacyPackages.${system}.alejandra);
  };
}
