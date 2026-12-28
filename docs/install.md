# Installing bobo-engine

The experimental [bobo engine](engines.md) runs JavaScript without Chrome.
Install bobo and bobo-engine from the same release. The helper is optional
and bobo checks its version at startup.

On Debian or Ubuntu, install both packages together. Use the same command
with the new files for an upgrade. If you upgrade only bobo, apt removes
bobo-engine, because the versions must match. dnf refuses such an upgrade.

```sh
sudo apt install ./bobo_VERSION_amd64.deb ./bobo-engine_VERSION_amd64.deb
```

On Fedora, use the two RPMs.

```sh
sudo dnf install ./bobo-VERSION-1.x86_64.rpm ./bobo-engine-VERSION-1.x86_64.rpm
```

Use `arm64` for Debian or `aarch64` for RPM on ARM. Installing bobo alone
still selects Chromium by default. With both packages, the engine satisfies
the browser dependency.

On macOS, install `bobo-VERSION.pkg` first, then `bobo-engine-VERSION.pkg`.
The helper goes in `/usr/local/bin`. The [uninstaller](../packaging/macos/uninstall.sh)
removes both packages.

Alternatively, extract the matching `bobo-engine-VERSION-OS-ARCH.tar.gz`
beside bobo or put the helper on PATH. The archives cover Linux and macOS
on amd64 and arm64. Windows has no sandbox for the helper and ships only bobo.

Run `bobo-engine check` to check the sandbox, then try
`bobo -engine bobo https://example.com/`. See [release verification](release.md#verify-a-release).
