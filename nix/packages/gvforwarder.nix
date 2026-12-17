{
  lib,
  buildGoModule,
  fetchFromGitHub,
}:

buildGoModule rec {
  pname = "gvforwarder";
  version = "0.9.1";

  src = fetchFromGitHub {
    owner = "containers";
    repo = "gvisor-tap-vsock";
    rev = "v${version}";
    hash = "sha256-yc8kGAN0NWIY1xE4eWihJ0coPsXaNI7cswYYTGmJ5Hk=";
  };

  vendorHash = null;

  patches = [
    ../../patches/gvisor-tap-vsock/0001-gvforwarder-add-tap-persistence-option.patch
  ];

  subPackages = [ "cmd/vm" ];

  env.CGO_ENABLED = 0;

  ldflags = [
    "-s"
    "-w"
  ];

  postInstall = ''
    mv "$out/bin/vm" "$out/bin/gvforwarder"
  '';

  meta = {
    description = "Guest network connector for gvisor-tap-vsock";
    homepage = "https://github.com/containers/gvisor-tap-vsock";
    license = lib.licenses.asl20;
    platforms = lib.platforms.linux;
    mainProgram = "gvforwarder";
  };
}
