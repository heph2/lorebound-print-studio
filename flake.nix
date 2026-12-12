{
  description = "Lorebound Print Studio local Silhouette bridge";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/f5c082a40f7571c266e74e80ae2e68aadd8a9fc7";

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" "aarch64-darwin" ];
      eachSystem = nixpkgs.lib.genAttrs systems;
    in {
      packages = eachSystem (system:
        let
          pkgs = import nixpkgs { inherit system; };
          python = pkgs.python3.withPackages (ps: [ ps.bleak ps.pyusb ps.libusb1 ]);
          revision = "bd63aa85efcfdb37e4a62aeb8c2a3b007bcd3025";
          driverSource = pkgs.fetchzip {
            url = "https://github.com/fablabnbg/inkscape-silhouette/archive/${revision}.tar.gz";
            hash = "sha256-FZsB3dijknjwwkue88rhj1pbgsxBVasR7HpUkIIxwYs=";
          };
          driver = pkgs.runCommand "silhouette-driver-${builtins.substring 0 7 revision}" { } ''
            mkdir -p "$out"
            cp -r ${driverSource}/silhouette "$out/silhouette"
            cp ${driverSource}/LICENSE "$out/LICENSE"
            printf '%s\n' '${revision}' > "$out/DRIVER_REVISION"
          '';
          source = pkgs.lib.fileset.toSource {
            root = ./.;
            fileset = pkgs.lib.fileset.unions [ ./bridge ./cli ];
          };
          bridge = pkgs.writeShellApplication {
            name = "lbstudio-bridge";
            runtimeInputs = [ python pkgs.cloudflared ] ++ pkgs.lib.optional pkgs.stdenv.isLinux pkgs.bluez;
            text = ''
              export PYTHONNOUSERSITE=1
              exec ${python}/bin/python ${source}/bridge/lbs_bridge.py --driver-path ${driver} "$@"
            '';
          };
        in { inherit bridge; default = bridge; });
      apps = eachSystem (system: {
        bridge = { type = "app"; program = "${self.packages.${system}.bridge}/bin/lbstudio-bridge"; };
        default = self.apps.${system}.bridge;
      });
    };
}
