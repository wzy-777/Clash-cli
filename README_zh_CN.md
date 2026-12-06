# Clash CLI

Clash CLI 是基于 ClashMeta（mihomo）Go 内核的终端客户端，源自 FlClash。Core 默认在进程内运行，只有
Linux 的 TUN 模式会使用特权 Rust helper。当前以 Linux 为主；macOS 适配暂缓，Windows
和 Android 不在支持范围内。Flutter GUI 代码已移除，本仓库只维护终端版本。

项目主页与安装说明：<https://wzy-777.github.io/Clash-cli/>

## 功能

- 九个页面：概览、代理、连接、日志、配置、设置、DNS、规则、IP 质量。
- 本地文件、订阅链接、分享链接导入配置，以及由 `store.json`（schema 6）支持的
  结构化自定义配置。
- goja JavaScript 扩展脚本、规则编辑与按配置扩展、provider / rule-provider 管理、
  geo 数据库更新、代理过滤预设。
- daemon 模式：控制协议、CLI attach、事件驱动的缓存一致性、订阅 / WebDAV 定时任务、
  `systemd --user` 服务。
- Linux TUN（helper 提权）与 Linux/macOS 系统代理。
- WebDAV 备份/恢复、仅恢复配置、更新检查、流量/内存详情、IP 质量与服务探测，
  以及七种界面语言。
- 可选浏览器面板（Metacubexd），由外部控制器在 `/ui/` 提供。
- 可脚本化命令：profiles、proxy、providers、rule-providers、geo、settings、filters、
  scripts、webdav、helper、daemon、dashboard、backup、restore、update、check。

## 在 Debian/Ubuntu 上安装

一条命令即可添加签名 apt 仓库并安装：

```bash
curl -fsSL https://wzy-777.github.io/Clash-cli/install.sh | sudo sh
```

之后用 `sudo apt upgrade` 即可升级。安装脚本只写入 keyring 和 apt 源，再执行
`apt-get install`；如果希望先阅读内容，可查看
<https://wzy-777.github.io/Clash-cli/install.sh>。也可以手动配置 apt：

```bash
sudo install -d -m 0755 /etc/apt/keyrings
curl -fsSL https://wzy-777.github.io/Clash-cli/clash-cli.gpg |
  sudo tee /etc/apt/keyrings/clash-cli.gpg >/dev/null
echo "deb [signed-by=/etc/apt/keyrings/clash-cli.gpg] https://wzy-777.github.io/Clash-cli/ stable main" |
  sudo tee /etc/apt/sources.list.d/clash-cli.list
sudo apt update
sudo apt install clash-cli
```

启用后台 daemon：

```bash
systemctl --user daemon-reload
systemctl --user enable --now clash-cli.service
```

每次发布也会把 `.deb` 上传到 GitHub release，供离线安装。仓库细节见
[tui/README.md](tui/README.md#install-from-the-apt-repository)。

## 构建与运行

```bash
git submodule update --init core/Clash.Meta
cd tui
make build
./bin/clash-cli --config ./profile.yaml --start
```

`make core`、`make helper`、`make bundle`、`make install` 用于打包特权 Core 和 TUN
helper；`make package-linux`、`make package-deb` 生成发布包。按键、数据目录、daemon
和打包细节见 [tui/README.md](tui/README.md)。

## 已知限制

- Go Core 尚未实现 MITM 证书工具。
- 导入旧 Flutter 应用的 `database.sqlite` 需要纯 Go SQLite 驱动，目前未打包；
  导出的 YAML 配置和订阅链接仍可正常导入。
- macOS 的 TUN、helper 打包和实机验证暂缓。

## 许可证

GPL-3.0，见 [LICENSE](LICENSE)。
