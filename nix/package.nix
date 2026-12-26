{ pkgs, self, ... }:
let
  # The release workflow writes nix/version into the commit that the latest tag names.
  version =
    if builtins.pathExists ./version then
      pkgs.lib.trim (builtins.readFile ./version)
    else
      "0.0.0-${self.sourceInfo.shortRev or (self.sourceInfo.dirtyShortRev or "dirty")}";

  # github: flakes omit submodules, so fetch ffmpeg-statigo at the commit that
  # third_party/ffmpeg-statigo pins, and the static library that its
  # lib.LibRelease selects.
  ffmpeg-statigo = pkgs.fetchFromGitHub {
    owner = "linuxmatters";
    repo = "ffmpeg-statigo";
    rev = "be64a644da808f433d03b56b24b7d094ec39f3c5";
    hash = "sha256-U+QYeX6ws02k1kQp8vsxM9K1lmv2IUGsg3RFLGz9aFQ=";
  };
  libraries = {
    x86_64-linux = {
      target = "linux-amd64";
      hash = "sha256-5mOdqEufHJHEF3ZVipeo3D/zSLR233HLWCs4crtq9dQ=";
    };
    aarch64-linux = {
      target = "linux-arm64";
      hash = "sha256-iWIkrPz+h1Dq01ngBKlOzthRkJcZd66p7FcZnsHlsJ0=";
    };
  };
  library = libraries.${pkgs.stdenv.hostPlatform.system} or libraries.x86_64-linux;
  libffmpeg = pkgs.runCommand "libffmpeg-8.1.3.0-${library.target}" { } ''
    mkdir -p $out
    tar -xzf ${
      pkgs.fetchurl {
        url = "https://github.com/linuxmatters/ffmpeg-statigo/releases/download/lib-8.1.3.0/ffmpeg-${library.target}.tar.gz";
        inherit (library) hash;
      }
    } -C $out
  '';
  runtime = import ./lib/go-ebitengine-runtime.nix { inherit pkgs; } ++ [ pkgs.gtk3 ];
  desktopFlags = [
    "-X main.mesaBin=${pkgs.mesa-demos}/bin"
    "-X main.gtkData=${pkgs.gtk3}/share/gsettings-schemas/${pkgs.gtk3.name}:${pkgs.adwaita-icon-theme}/share"
  ];
in
pkgs.buildGoModule {
  pname = "jive-vocals";
  inherit version;
  src = self;
  # Build from the module cache, so cgo reads the headers in the replaced
  # ffmpeg-statigo directory.
  proxyVendor = true;
  vendorHash = "sha256-E9f0A/gXylfon0eYuW+o8Mql65j1yLoOvFSDD/MUb+k=";
  subPackages = [ "cmd/jive-vocals" ];
  # Link libffmpeg.a from the store, because the sandbox cannot download it.
  env = {
    CGO_ENABLED = 1;
    CGO_LDFLAGS = "-L${libffmpeg}/${builtins.replaceStrings [ "-" ] [ "_" ] library.target}";
    # The desktop loads the graphics libraries and GTK at run time.
    NIX_LDFLAGS = "-rpath ${pkgs.lib.makeLibraryPath runtime}";
  };
  dontPatchELF = true;
  nativeBuildInputs = [ pkgs.addDriverRunpath ];
  postInstall = ''
    install -Dm644 packaging/jive-vocals.desktop -t "$out/share/applications"
    install -Dm644 pages/icon.svg "$out/share/icons/hicolor/scalable/apps/jive-vocals.svg"
    install -Dm644 internal/desktop/fonts/*-OFL.txt internal/fonts/NotoSansCJK-OFL.txt -t "$out/share/doc/jive-vocals"
    install -Dm644 internal/desktop/icons/OFL.txt "$out/share/doc/jive-vocals/FontAwesome-OFL.txt"
    install -Dm644 internal/desktop/flags/LICENSE "$out/share/doc/jive-vocals/flag-icons-LICENSE"
  '';
  postFixup = ''
    addDriverRunpath "$out/bin/jive-vocals"
  '';
  postPatch = ''
    mkdir -p third_party
    rm -rf third_party/ffmpeg-statigo
    cp -r ${ffmpeg-statigo} third_party/ffmpeg-statigo
    chmod -R u+w third_party/ffmpeg-statigo
  '';
  ldflags = [
    "-s"
    "-w"
    "-X main.version=${version}"
  ]
  ++ desktopFlags;
  # The development shell gives these to `just build`.
  passthru = { inherit desktopFlags; };
  meta = {
    description = "Raw microphone recordings into broadcast-ready audio";
    homepage = "https://linuxmatters.sh/jive/vocals/";
    license = pkgs.lib.licenses.gpl3Only;
    mainProgram = "jive-vocals";
    platforms = builtins.attrNames libraries;
  };
}
