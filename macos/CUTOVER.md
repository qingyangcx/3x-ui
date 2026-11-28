# 切换到 3x-ui（macOS）/ Cutover

> 需要用户明确同意后才执行。全部是用户级 LaunchAgent，**不需要 sudo**。
> 当前：`sh.brew.xray`（/opt/homebrew/etc/xray/config.json，VLESS+WS 127.0.0.1:10000，stats API 127.0.0.1:10085）
> ← cloudflared `com.qingyang.cloudflared-proxy`（proxy.afterschoolplay.com → 10000）。旧后台 `com.qingyang.xray-admin`（8899）。
> 切换后：3x-ui 面板 `com.github.3x-ui` 托管自己的 xray，监听 127.0.0.1:10000，同 UUID、同 ws path，cloudflared 不用改。
> 预计中断：几秒（停 brew xray → 面板 xray 绑定 10000）。

## 0. 准备

```sh
cd ~/Personal/3x-ui
git switch macos-port && git pull          # 或合并后用 main
XRAY_ZIP=/tmp/xui-dl/xray.zip ./macos/build.sh   # 或直接 ./macos/build.sh（下载最新 Xray）

# 切换当刻再备份一次（8899 后台可能改过 config.json）
TS=$(date +%Y%m%d-%H%M%S); mkdir -p ~/Personal/3x-ui-backup
cp -p /opt/homebrew/etc/xray/config.json ~/Personal/3x-ui-backup/config.json.$TS
cp -p ~/Personal/3x-ui-backup/config.json.$TS ~/Personal/3x-ui-backup/config.json.pre-cutover
cp -p ~/Library/LaunchAgents/sh.brew.xray.plist ~/Personal/3x-ui-backup/sh.brew.xray.plist.$TS
cp -p ~/proxy-setup/admin/data.json ~/Personal/3x-ui-backup/xray-admin-data.json.$TS 2>/dev/null || true
```

## 1. 移除测试实例（占用 2053/2096/62789/11111，与正式实例冲突）

```sh
LABEL=com.github.3x-ui.test INSTALL_DIR=~/Personal/3x-ui-test/app DATA_DIR=~/Personal/3x-ui-test/data \
  LOG_DIR=~/Personal/3x-ui-test/logs ./macos/uninstall.sh --purge
lsof -nP -iTCP:2053 -iTCP:2096 -iTCP:62789 -sTCP:LISTEN   # 应为空
```

## 2. 安装正式面板（先不建 10000 入站）

```sh
umask 077; [ -f ~/Library/Application\ Support/x-ui/panel-pass ] || { mkdir -p ~/Library/Application\ Support/x-ui; openssl rand -hex 12 > ~/Library/Application\ Support/x-ui/panel-pass; }
XUI_PORT=2053 XUI_LISTEN=127.0.0.1 XUI_USERNAME=admin \
XUI_PASSWORD="$(cat ~/Library/Application\ Support/x-ui/panel-pass)" ./macos/install.sh
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:2053/     # 200
```

（想继续用 Homebrew 的 xray：加 `XUI_XRAY_BINARY=/opt/homebrew/bin/xray`。默认用自带的 bin/xray-darwin-arm64。）

## 3. 停 brew xray，导入 10000 入站（中断从这里开始）

```sh
brew services stop xray
lsof -nP -iTCP:10000 -sTCP:LISTEN            # 应为空
XUI_BASE_URL=http://127.0.0.1:2053 XUI_USERNAME=admin \
XUI_PASSWORD="$(cat ~/Library/Application\ Support/x-ui/panel-pass)" \
python3 ./macos/import-xray-config.py --config ~/Personal/3x-ui-backup/config.json.pre-cutover \
  --listen 127.0.0.1 --port 10000 --remark cf-ws
lsof -nP -iTCP:10000 -sTCP:LISTEN            # 应为 xray-darwin-arm64
```

## 4. 验证

- 外部客户端（windows-nanjing / sony-tv）照常连 proxy.afterschoolplay.com，能上网。
- 面板「入站」里 cf-ws 的两个客户端流量开始增长。
- `launchctl list | grep -E 'cloudflared|3x-ui'` 两者都在。

失败 → 立刻按 ROLLBACK.md 回滚。

## 5. 收尾（可选，用户决定）

- 旧后台 8899 依赖 127.0.0.1:10085 和 config.json，切换后它的增删用户**不再生效**（只会改 config.json）。建议停用：
  `launchctl bootout gui/$(id -u)/com.qingyang.xray-admin`
  （彻底移除：把 ~/Library/LaunchAgents/com.qingyang.xray-admin.plist 挪到备份目录）
- `brew services stop` 已去掉 brew xray 的开机自启；`brew uninstall xray` 不需要，留着便于回滚。
