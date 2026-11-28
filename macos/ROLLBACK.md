# 回滚到 Homebrew xray / Rollback

> 不需要 sudo。目标：恢复 `sh.brew.xray` 监听 127.0.0.1:10000 + 10085，cloudflared 照常。

```sh
# 1. 停 3x-ui 面板（会连带停掉它的 xray）
launchctl bootout gui/$(id -u)/com.github.3x-ui 2>/dev/null || true
pkill -f 'xray-darwin-arm64' 2>/dev/null || true      # 兜底：残留的面板 xray
lsof -nP -iTCP:10000 -sTCP:LISTEN                      # 应为空

# 2. 确认 brew 的 config.json 没被改；改了就用备份还原
shasum -a 256 /opt/homebrew/etc/xray/config.json ~/Personal/3x-ui-backup/config.json.pre-cutover
# 不一致时：
# cp -p ~/Personal/3x-ui-backup/config.json.pre-cutover /opt/homebrew/etc/xray/config.json
/opt/homebrew/bin/xray run -test -c /opt/homebrew/etc/xray/config.json

# 3. 启动 brew xray
brew services start xray
sleep 2; lsof -nP -iTCP:10000 -iTCP:10085 -sTCP:LISTEN   # 两个端口都是 xray

# 4. 旧后台（如果切换时停过）
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.qingyang.xray-admin.plist 2>/dev/null || \
  launchctl kickstart -k gui/$(id -u)/com.qingyang.xray-admin
lsof -nP -iTCP:8899 -sTCP:LISTEN

# 5. cloudflared 一般不用动；隧道异常时再重启
launchctl list | grep com.qingyang.cloudflared-proxy
# launchctl kickstart -k gui/$(id -u)/com.qingyang.cloudflared-proxy
```

可选：彻底卸载 3x-ui（`./macos/uninstall.sh` 保留数据；`--purge` 连 DB 一起删）。
数据在 ~/Library/Application Support/x-ui，日志在 ~/Library/Logs/x-ui。
