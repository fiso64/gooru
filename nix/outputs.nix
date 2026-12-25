{ self, nixpkgs }:

let
  supportedSystems = [ "x86_64-linux" "aarch64-linux" ];
  forAllSystems = nixpkgs.lib.genAttrs supportedSystems;
  version = builtins.replaceStrings [ "\n" ] [ "" ] (builtins.readFile ../VERSION);
  revision = if self ? rev then self.rev else if self ? dirtyRev then builtins.replaceStrings [ "-dirty" ] [ "" ] self.dirtyRev else "unknown";
  dirty = if self ? dirtyRev then "true" else "false";
  development = import ./build-channel.nix;
in {
  packages = forAllSystems (system:
    let
      pkgs = nixpkgs.legacyPackages.${system};
      frontend = pkgs.buildNpmPackage {
        pname = "gooru-frontend";
        version = version;
        src = ../frontend;
        npmDepsHash = "sha256-trd+7mn4+HpZ88MWLIQbPd1oO2RImpOhzX3uW2EYVrg=";
        npmBuildScript = "build";
        installPhase = ''
          runHook preInstall
          mkdir -p $out
          cp -r build/. $out/
          runHook postInstall
        '';
      };
    in {
      default = (pkgs.buildGoModule.override { go = pkgs.go_1_27; }) {
        pname = "gooru";
        version = version;
        src = ../.;
        vendorHash = "sha256-tqE52Rru66H5lanT97FrziTdpDOAHch1iHhkU/Yahgg=";
        subPackages = [ "cmd/gooru" ];
        tags = [ "govips" ];
        # Vector instructions, without which smart search is about ten times slower.
        env.GOEXPERIMENT = "simd";
        ldflags = [
          "-X=gooru.local/internal/buildinfo.Version=${version}"
          "-X=gooru.local/internal/buildinfo.Revision=${revision}"
          "-X=gooru.local/internal/buildinfo.Dirty=${dirty}"
          "-X=gooru.local/internal/buildinfo.Development=${if development then "true" else "false"}"
        ];
        nativeBuildInputs = [ pkgs.pkg-config ];
        buildInputs = [ pkgs.vips ];

        postInstall = ''
          mkdir -p $out/share/gooru/frontend
          cp -r ${frontend}/. $out/share/gooru/frontend/
          mkdir -p $out/share/doc/gooru
          cp LICENSE THIRD_PARTY_NOTICES.md $out/share/doc/gooru/
        '';

        meta = {
          description = "Content-centric tool for tagging and organizing local files";
          homepage = "https://github.com/fiso64/gooru";
          license = pkgs.lib.licenses.agpl3Only;
          mainProgram = "gooru";
          platforms = supportedSystems;
        };
      };
    });

  # What the tests need to run on the image code of the packages.
  devShells = forAllSystems (system:
    let
      pkgs = nixpkgs.legacyPackages.${system};
    in {
      default = pkgs.mkShell {
        packages = [ pkgs.go_1_27 pkgs.pkg-config pkgs.vips pkgs.ffmpeg-headless pkgs.strace ];
        env.GOEXPERIMENT = "simd";
      };
    });

  nixosModules.default = import ./module.nix { inherit self; };

  checks = import ./checks.nix {
    inherit self nixpkgs supportedSystems;
  };
}
