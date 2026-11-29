# H-Reader 桌面打包指南

先从下表选择交付格式，再到对应平台查看命令。除非特别说明，命令从仓库根目录执行。Windows 和 Linux 示例使用 x64。

| 交付格式 | 用户怎么使用 | 打包环境 |
| --- | --- | --- |
| [Windows](#windows) 便携版 `.exe` | 下载后直接启动 | Windows，或从 macOS／Linux 交叉编译 |
| Windows `Setup.exe` | 运行安装向导，可在系统中卸载 | Windows、macOS 或 Linux，另需 NSIS |
| [macOS](#macos) `.app.zip` | 在 Finder 中双击。作为附件分发时先压缩为 ZIP | macOS，需 Xcode 命令行工具 |
| macOS `.dmg` | 打开磁盘映像，将应用拖入「应用程序」 | macOS |
| [Linux](#linux) `.deb` | 在 Ubuntu／Debian 上用 APT 安装 | Linux，或交叉编译 ELF 后用 Wails 打包 |
| Linux `.AppImage` | 添加执行权限后运行 | 与目标架构匹配的 Linux 环境 |

## 构建前准备

- 从目标发布标签取干净源码，记录标签对应的提交。使用项目规定的 Go 版本、Wails CLI 和 npm。Wails 任务会构建前端并生成 bindings。手动运行 `go build` 时，先构建 `frontend/dist`，若 Go 暴露给前端的方法有变化，先按项目任务更新 bindings。
- 建议在独立构建目录里区分各平台产物。Windows 和 Linux 默认都使用 `bin/`，macOS 及 Linux 的原始可执行文件默认都叫 `bin/hreader`。
- 对外附件文件名带上版本和架构，例如 `H-Reader-v1.0.1-beta.20261129.1-Linux-amd64.deb`。macOS 和 Windows 的系统版本字段通常保持数值格式，完整 beta 标签可以放在附件名和发行页上。
- 打包完成后检查格式、架构和版本，再计算 SHA-256。交叉编译和静态检查只能确认产物结构，启动或安装需要在目标系统上验证。

## Windows

### 便携版 EXE

```sh
wails3 task windows:build ARCH=amd64 CGO_ENABLED=0
file bin/hreader.exe
```

入口为 [Windows Taskfile](build/windows/Taskfile.yml)。任务会生成包含图标、清单和版本的 `.syso`，再生成带 GUI 子系统的 `bin/hreader.exe`。本次发布从 Mac 交叉编译，生产构建使用 `GOOS=windows GOARCH=amd64 CGO_ENABLED=0` 和 `-tags production -ldflags='-w -s -H windowsgui'`。手工构建前，使用 `windows:generate:syso` 生成与目标架构匹配的资源文件。

**常见问题**

- 便携版省去了安装过程，应用配置仍按应用自身的路径保存。如果目标电脑没有 WebView2 Runtime，需要先安装。离线环境可以预备 Microsoft 的离线运行时安装包。[Microsoft WebView2 分发文档](https://learn.microsoft.com/en-us/microsoft-edge/webview2/concepts/distribution)
- x64 应用应显示为 `PE32+`、`x86-64`。若架构不符，同时检查 `ARCH` 和旧的 `.syso` 文件。

### NSIS 安装器

```sh
wails3 task windows:package ARCH=amd64 CGO_ENABLED=0
```

需要 `makensis`。默认任务使用 [project.nsi](build/windows/nsis/project.nsi)，生成 WebView2 引导程序并将便携版 EXE 打进安装器。输出为 `bin/hreader-amd64-installer.exe`，发布时可重命名为带版本号的 `Setup.exe`。

若已有编译好的 `bin/hreader.exe`，可单独执行安装器步骤。在 POSIX shell 中从仓库根目录运行：

```sh
repo_root="$PWD"
wails3 generate webview2bootstrapper -dir "$repo_root/build/windows/nsis"
(
  cd "$repo_root/build/windows/nsis"
  makensis "-DARG_WAILS_AMD64_BINARY=$repo_root/bin/hreader.exe" project.nsi
)
```

**常见问题**

- 本次 Mac 缺少 `makensis`。使用 Homebrew 配置的镜像下载 NSIS 3.13，核对 SHA-256 后解包到临时目录。用完整路径运行 `makensis`，将 `NSISDIR` 指向解包后的 `share/nsis`，无需全局安装。
- 安装器外层可能被 `file` 识别为 `PE32 / Intel 80386 / Nullsoft Installer`。内层程序的架构要对原始 `bin/hreader.exe` 单独检查。
- WebView2 Evergreen 引导程序在需要安装运行时时会联网。Windows 实测应覆盖双击、安装、启动和卸载，并记录签名状态。[Microsoft WebView2 分发文档](https://learn.microsoft.com/en-us/microsoft-edge/webview2/concepts/distribution)

## macOS

`.app.zip` 解压后得到可直接打开的 `H-Reader.app`。`.dmg` 打开后可以把同一个应用拖到「应用程序」。按芯片分开发行能减少下载量。通用版适合需要同时支持两种芯片的场景。

### 从源码构建应用

在 macOS 上安装 Xcode 命令行工具。选择一个命令运行，应用输出到 `bin/hreader.app`。连续运行多个命令时，先把每次生成的包移到不同目录，避免被下次构建覆盖。[macOS Taskfile](build/darwin/Taskfile.yml)

```sh
wails3 task darwin:package ARCH=arm64    # Apple Silicon
wails3 task darwin:package ARCH=amd64    # Intel
wails3 task darwin:package:universal     # 两种芯片
```

项目的 `darwin:package:dmg` 还会创建带背景的 DMG。当前仓库缺少该任务默认使用的 `build/darwin/dmg-background.png`，可准备背景图，或使用下面的 `hdiutil` 命令生成标准拖拽安装盘。

### 从现有构建生成两个 DMG 和两个 ZIP

发布 `v1.0.1-beta.20261129.1` 时，分别留下了 `mac-arm64` 和 `mac-amd64` 两个 Go 生产二进制。手工编译时使用 `GOARCH=arm64` 或 `GOARCH=amd64`，并设置 `CGO_ENABLED=1`、`MACOSX_DEPLOYMENT_TARGET=12.0`，执行 `go build -tags production -trimpath`。手工编译 Intel 版时若遗漏 CGO，Wails 原生窗口实现会缺失，导致编译报未定义符号。

打包时复用同一构建的通用 `H-Reader.app` 作为模板。下面整理了实际用过的命令，复现时将三个输入路径换成已有的包和二进制。

```sh
set -eu
version=v1.0.1-beta.20261129.1
template=/absolute/path/to/H-Reader.app
arm_binary=/absolute/path/to/mac-arm64
intel_binary=/absolute/path/to/mac-amd64
out="$PWD/bin"
mkdir -p "$out"

for arch in arm64 x86_64; do
  binary="$arm_binary"
  if [ "$arch" = x86_64 ]; then
    binary="$intel_binary"
  fi

  stage="$(mktemp -d /tmp/hreader-dmg.XXXXXX)"
  app="$stage/H-Reader.app"
  prefix="$out/H-Reader-$version-macOS-$arch"
  ditto "$template" "$app"
  install -m 755 "$binary" "$app/Contents/MacOS/hreader"
  codesign --force --deep --sign - "$app"
  codesign --verify --deep --strict "$app"
  test "$(lipo -archs "$app/Contents/MacOS/hreader")" = "$arch"

  ln -s /Applications "$stage/Applications"
  hdiutil create -volname H-Reader -srcfolder "$stage" -format UDZO "$prefix.dmg"
  hdiutil verify "$prefix.dmg"

  ditto -c -k --sequesterRsrc --keepParent "$app" "$prefix.app.zip"
  check="$(mktemp -d /tmp/hreader-zip-check.XXXXXX)"
  ditto -x -k "$prefix.app.zip" "$check"
  unpacked="$check/H-Reader.app"
  test "$(lipo -archs "$unpacked/Contents/MacOS/hreader")" = "$arch"
  codesign --verify --deep --strict "$unpacked"
  cmp "$app/Contents/MacOS/hreader" "$unpacked/Contents/MacOS/hreader"
  shasum -a 256 "$prefix.dmg" "$prefix.app.zip"
done
```

最初生成通用 DMG 时，`hdiutil create` 在受限环境里报「设备未配置」。允许访问 macOS 磁盘映像服务后重跑成功。生成两个单架构 DMG 时沿用了可访问该服务的环境。

### 体积和验证结果

| 芯片 | DMG | 应用 ZIP |
| --- | ---: | ---: |
| Apple Silicon（arm64） | 32.0 MiB | 28.3 MiB |
| Intel（x86_64） | 33.4 MiB | 29.6 MiB |
| 通用版 | 65.0 MiB | 57.8 MiB（本地对照） |

单架构 DMG 相比通用版小约 49%–51%。两种芯片上，ZIP 又比对应的 DMG 小约 4 MiB。通用二进制包含两个架构的程序和各自嵌入的前端资源及离线词典，体积因此接近两份单架构程序的总和。

两个单架构 DMG 均通过 `hdiutil verify`。打包前确认了架构和应用签名，ZIP 解压后也通过了同样的校验，且可执行文件与打包前逐字节一致。GitHub 上四份单架构附件的 SHA-256 与本地一致，两站均保留通用 DMG。此次未从这些新附件安装并启动应用。[GitHub 发行页](https://github.com/YxMingY/H-Reader/releases/tag/v1.0.1-beta.20261129.1) · [Gitee 发行页](https://gitee.com/xming-kaede/hreader/releases/tag/v1.0.1-beta.20261129.1)

本次应用使用 ad-hoc 临时签名，未经 Apple 公证。公开分发所需的 Developer ID 签名和公证须另行配置。需要验证 Finder 启动和 PDF 交互时，按仓库 `AGENTS.md` 使用隔离的 QA 应用。[Apple 公证指南](https://developer.apple.com/documentation/security/notarizing-macos-software-before-distribution)

## Linux

### DEB 安装包

优先在 x64 Linux 构建机上打包。当前 Wails 依赖默认走 **GTK 3 + WebKitGTK 4.1**。先准备 C 编译器、`pkg-config`、`libgtk-3-dev` 和 `libwebkit2gtk-4.1-dev`，并检查 `pkg-config --exists gtk+-3.0 webkit2gtk-4.1`。随后执行：

```sh
wails3 task linux:build ARCH=amd64
wails3 task linux:generate:dotdesktop
# 将下方配置路径换成本次发布使用的 nfpm 配置副本。
GOARCH=amd64 wails3 tool package -name hreader -format deb \
  -config /path/to/release-nfpm.yaml -out bin
```

以 [nfpm 配置](build/linux/nfpm/nfpm.yaml) 为模板。在副本里将版本设为本次 beta 对应的 Debian 版本，例如 `1.0.1~beta.20261129.1`。模板的 `release: "1"` 会追加 Debian 修订号。补齐维护者字段，并让 DEB 的 `Depends` 匹配实际链接的库。本次产物声明了 `libc6 (>= 2.34)`、`libgtk-3-0` 和 `libwebkit2gtk-4.1-0`。模板默认写的是 GTK 4 依赖，只有明确用 `gtk4` 标签构建并验证过 GTK 4／WebKitGTK 6.0 时才使用这组依赖。

```sh
dpkg-deb -I ./H-Reader-Linux-amd64.deb
dpkg-deb -c ./H-Reader-Linux-amd64.deb
sudo apt install ./H-Reader-Linux-amd64.deb
```

**常见问题**

- 非 Linux 主机上的项目任务默认走 Docker。没有 Docker 时，优先找 Linux 构建机。本次在 Mac 上使用 Zig、pkgconf 和 Debian Bookworm amd64 sysroot。将构建包解到临时 sysroot，用 `PKG_CONFIG_SYSROOT_DIR` 和 `PKG_CONFIG_LIBDIR` 指向对应头文件和库路径，再用 `GOOS=linux GOARCH=amd64 CGO_ENABLED=1` 及目标为 `x86_64-linux-gnu.2.36` 的 `zig cc` 交叉编译。最终移除 Zig 0.14 不支持的 `-rpath-link` 参数才链接成功。
- 当前 Wails 版本的 `purego` WebKit 后端交叉编译失败。应用需要走可用的 Linux GUI 后端，编译成无界面的服务端不能代替桌面包。
- 用 `file` 和 `objdump -p` 检查 ELF 架构、动态依赖和是否意外带上构建机的库路径。依赖和 glibc 版本决定目标发行版兼容范围。Ubuntu 24.04 将 GTK 3 库打包为 `libgtk-3-0t64`，实际安装应让 APT 解析依赖并验证启动。[Ubuntu GTK 3](https://packages.ubuntu.com/noble/amd64/libgtk-3-0t64) · [Ubuntu WebKitGTK 4.1](https://packages.ubuntu.com/noble/libwebkit2gtk-4.1-0)
- 本次 DEB 已核对元数据、文件清单和包内 ELF，尚未在 Linux 上实装。

### AppImage

项目的标准流程使用与目标同架构的 Linux 构建机。[AppImage 任务](build/linux/Taskfile.yml) 和 [linuxdeploy 脚本](build/linux/appimage/build.sh) 负责打包。该任务构建 Linux 程序、生成 `.desktop` 文件，再调用 linuxdeploy 打包。脚本用 `uname -m` 选择 linuxdeploy 架构。

```sh
wails3 task linux:create:appimage ARCH=amd64
```

打包后进入产物目录，用户可以这样运行：

```sh
chmod +x ./hreader.AppImage
./hreader.AppImage
```

**常见问题**

- linuxdeploy 本身也是 AppImage。执行时报 FUSE 错误时，先核对宿主支持。Ubuntu 24.04 的 FUSE 2 兼容库名为 `libfuse2t64`。支持的 AppImage 可用 `--appimage-extract-and-run`，也可用 `--appimage-extract` 解包后运行 `squashfs-root/AppRun`，适合容器内排查。[AppImage FUSE 文档](https://docs.appimage.org/user-guide/troubleshooting/fuse.html)
- AppImage 的可移植范围仍受 glibc、架构和宿主图形栈影响。GTK、WebKitGTK 的动态库和 WebKit 子进程是否能正常找到，要从干净的目标系统上验证。当前标签的 Linux 端 Wails／linuxdeploy 任务尚未实测。

#### 在 macOS 上打包 Linux x86-64 AppImage

`v1.0.1-beta.20261129.1` 复用了 DEB 构建产出的 Linux x86-64 ELF，并在 Apple Silicon Mac 上手工组装 AppImage Type 2。macOS 运行本机的 SquashFS 工具，Linux 版 Type 2 运行时作为文件前缀写进产物。[AppImage AppDir 结构](https://docs.appimage.org/packaging-guide/manual.html) · [官方 Type 2 运行时](https://github.com/AppImage/type2-runtime/releases)

1. 下载官方 `runtime-x86_64`，按发行页核对 SHA-256。本次使用 `continuous` 构建，对应的 SHA-256 为 `617aa77314d57c8b8e4fae9c3f0b35af7b30d5529cb69e98f64f92510ed98a46`。该下载地址会随上游更新，复现时要保留已校验的运行时文件。
2. 准备 macOS 版 `mksquashfs` 和 `unsquashfs`。本次从 Homebrew 配置的镜像下载 SquashFS 4.7.5 和 LZO 2.10 的 arm64 bottle，按 Homebrew 元数据校验后解包到临时目录。用 `otool -L` 检查工具依赖。直接运行解包的工具时，需要让 `DYLD_LIBRARY_PATH` 包含临时目录中的 LZO 库以及本机的 lz4、xz 和 zstd 库。这个设置仅用于运行构建工具。
3. 在空的临时目录中执行下面的命令。将三个输入路径替换为本次已构建并验证的 Linux 程序、生成的桌面文件和项目图标。若工具未加入 `PATH`，使用它们的绝对路径。

```sh
set -eu
linux_binary=/absolute/path/to/linux/amd64/hreader
desktop_file=/absolute/path/to/build/linux/hreader.desktop
icon_file=/absolute/path/to/build/appicon.png
runtime=/absolute/path/to/runtime-x86_64
appdir=H-Reader.AppDir
artifact=H-Reader-v1.0.1-beta.20261129.1-Linux-x86_64.AppImage

mkdir -p "$appdir/usr/bin"
install -m 755 "$linux_binary" "$appdir/usr/bin/hreader"
install -m 644 "$desktop_file" "$appdir/hreader.desktop"
install -m 644 "$icon_file" "$appdir/hreader.png"
ln -s hreader.png "$appdir/.DirIcon"
cat > "$appdir/AppRun" <<'SH'
#!/bin/sh
appdir="${APPDIR:-$(dirname -- "$0")}"
exec "$appdir/usr/bin/hreader" "$@"
SH
chmod 755 "$appdir/AppRun"

mksquashfs "$appdir" payload.squashfs -noappend -all-root -no-xattrs -comp gzip -no-progress
cat "$runtime" payload.squashfs > "$artifact"
chmod 755 "$artifact"

offset=$(wc -c < "$runtime" | tr -d ' ')
unsquashfs -ll -offset "$offset" "$artifact"
unsquashfs -cat -offset "$offset" "$artifact" usr/bin/hreader | cmp - "$linux_binary"
unsquashfs -cat -offset "$offset" "$artifact" AppRun | sh -n
file "$artifact"
shasum -a 256 "$artifact"
```

本次确认产物是 x86-64 ELF，文件头含 AppImage Type 2 标记，SquashFS 从 ELF 节表结束处的第 944632 字节偏移开始。包内 `AppRun` 可执行且通过 shell 语法检查，桌面文件和图标齐全，解包出的程序与 DEB 构建产出的 ELF 逐字节一致。产物约 25 MB，SHA-256 为 `39f53f64d998ece5fa85ff8d36ac509a103695a842faf54d62ee677459fe36ec`，与 GitHub 发行页附件一致。GitHub 和 Gitee 均已列出该附件。[GitHub 发行页](https://github.com/YxMingY/H-Reader/releases/tag/v1.0.1-beta.20261129.1) · [Gitee 发行页](https://gitee.com/xming-kaede/hreader/releases/tag/v1.0.1-beta.20261129.1)

这份 AppImage 使用宿主系统的 GTK 3 和 WebKitGTK 4.1。验证在 macOS 上通过静态检查和解包完成，Linux 桌面启动、FUSE 挂载和 PDF 交互仍待实测。
