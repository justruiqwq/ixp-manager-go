# 从 PHP 版 IXP Manager 迁移到 Go 版

本文说明如何把一套**正在运行的 PHP 版 IXP Manager（v7.4.1）**切换到 Go 版，同时做到数据零改动、可随时回滚。全新安装请看 [《部署教程》](deployment.zh.md)。

---

## 0. 迁移原理（先读这个）

Go 版和 PHP 版是**同一个应用的两个实现**：

* 读写**同一个 MySQL 库**，表名、列名（包括 Doctrine 时代留下的驼峰列）、枚举值全部一致；Go 版不会新增或修改任何表结构。
* 读取**同一份 `.env`**，键名与 Laravel 完全兼容（`DB_*`、`APP_KEY`、`GRAPHER_*`、`2FA_*`、`IXP_FE_*`……）。
* 共用**同一个 `storage/` 目录**：文档库（`storage/docstore`、`storage/docstore_customers`）和配线架端口文件（`storage/files/ppp`）路径规则相同，Go 版直接提供 PHP 版上传过的文件。
* 账户兼容：bcrypt 密码哈希（`$2y$`）、API 密钥（`ixpm_<id>_<secret>` 格式及校验值）、TOTP 双因素密钥（`user_2fa` 表）**全部沿用**，用户无需重置任何凭据。
* URL 兼容：`/api/v4/*`、`/admin/api/v4/*`、`/apiv1/*`（旧别名）、`/grapher/*`、`/public/*` 静态资源与 PHP 版路径相同；现有脚本、MRTG/smokeping 集成和路由器拉取配置的 URL **不需要改**。

**不兼容、需要了解的部分**：

| 项目 | PHP 版 | Go 版 |
|---|---|---|
| Web 界面 | Foil 模板，可用 skin 覆盖 | React SPA（英文/中文），**不支持 Foil skin** |
| 路由器配置模板 | `resources/views/api/v4/router/*/…foil.php`，可 skin | 内置上游全部标准模板（bird / bird2 / bird2-2025 × server / collector / as112），输出与 PHP 一致（忽略空行）；**自定义模板需要移植**（见 §7） |
| 会话 | Laravel session（cookie 加密） | 独立会话存储（`storage/framework/sessions` 文件，格式不同）→ **切换后所有用户需重新登录** |
| 调度器 | `php artisan schedule:run` | `ixpm schedule:run`（任务表一致） |
| `SESSION_DRIVER=database` | 支持 | 不支持，请用 `file`（默认） |

因为两边可以同时指向同一个库运行，迁移可以**并行验证**：先让 Go 版在另一个端口跑起来，对照 PHP 版检查无误后再切流量。

## 1. 迁移前检查清单

1. **PHP 版版本必须是 v7.4.1**（`php artisan --version`）。Go 版按 v7.4.1 的表结构编码。如果还在旧版本，先用上游流程升级 PHP 版并跑完迁移。
2. **完整备份**：`mysqldump --single-transaction ixp > ixp-$(date +%F).sql`；`tar czf storage-backup.tgz /var/www/ixp/storage`。
3. 记录关键配置：`cat .env`、`php artisan route:list`（备查）、当前使用的 skins（`resources/skins/` 下有哪些覆盖）。
4. 确认 PHP 版 `.env` 的 `APP_KEY`、`DB_*` 可供 Go 版使用。
5. 列出 cron：`crontab -l`，找到 `php artisan schedule:run` 那一行（迁移后要删）。
6. 列出正在使用的外部集成：MRTG/SmokePing/sFlow 配置文件由 `grapher:generate-configuration` 生成（两版输出一致），Bird's Eye、bgpq3/4、Zendesk、PeeringDB、RIPE Atlas —— 它们的 `.env` 键完全相同。

## 2. 并行部署（切换前）

### 2.1 构建并放到 PHP 版旁边

```bash
cd /opt/ixpm/ixp-manager-go && make build
sudo cp bin/ixpm /opt/ixpmanager/bin/ixpm
```

为了让 Go 版共用 PHP 版的 `storage/`，把 `--base` 指向 PHP 版目录（以常见的 `/var/www/ixp` 为例）：

```bash
sudo -u www-data /opt/ixpmanager/bin/ixpm --env /var/www/ixp/.env --base /var/www/ixp serve --listen 127.0.0.1:8090
curl -s http://127.0.0.1:8090/health        # {"status":"ok"}
```

> Go 版的会话文件写在 `<base>/storage/framework/sessions`，与 Laravel 同目录但文件名/格式不同，互不干扰。

### 2.2 对照验证

把下面的 :8090 换成 Go 版端口，:80 换成 PHP 版（经 nginx）端口：

```bash
# 1) 健康检查
curl -s http://127.0.0.1:8090/health

# 2) API v4 对照（自动比较 57 个端点的归一化输出）
cd /opt/ixpm/ixp-manager-go && python3 -I tools/apicmp.py

# 3) 路由器配置逐字节对照（忽略 # Generated 时间行与空行）
norm() { grep -v '^# Generated' | sed 's/[[:space:]]*$//' | grep -v '^[[:space:]]*$'; }
for h in rs1-lan1-ipv4 rc1-lan1-ipv4 as112-lan1-ipv4 b2-rs1-lan1-ipv6; do
  ( cd /var/www/ixp && sudo -u www-data php artisan router:generate-configuration $h ) | norm > /tmp/php-$h.conf
  /opt/ixpmanager/bin/ixpm --env /var/www/ixp/.env router:generate-configuration $h | norm > /tmp/go-$h.conf
  diff /tmp/php-$h.conf /tmp/go-$h.conf > /dev/null && echo "$h OK" || echo "$h DIFF"
done

# 4) 用一个测试账号登录 Web 界面，逐页检查客户、接口、交换机、路由器、文档库、配线架。
```

浏览器里打开 `https://ixp.example.net:8090`（或临时 nginx location）确认中文/英文切换、双因素登录、客户详情、路由器配置生成、文档下载（验证共用 `storage/`）都正常。

## 3. 切换

1. （可选）进入维护：在 nginx 返回 503，或选一个低峰时间窗。
2. **停掉 PHP 调度器**：注释 crontab 中的 `php artisan schedule:run`。
3. 安装 Go 版的 systemd 单元与调度器（见部署教程 §7.2），`--env /var/www/ixp/.env --base /var/www/ixp`。
4. 把 nginx 的 `fastcgi_pass`/PHP location 改为 `proxy_pass http://127.0.0.1:8000;`（整站一个 location 即可，见部署教程 §7.3），`nginx -t && systemctl reload nginx`。
5. 用真实域名登录一次，确认 `/api/v4/ping`、`/grapher/...`、路由器配置 URL 对外可达。
6. 通知用户：需要重新登录（会话不迁移）；密码、2FA、API 密钥不变。

## 4. 切换后清理

* 保留 `/var/www/ixp` 整个目录 **至少两周**，作为回滚手段。
* 回滚窗口结束后，可以删除 PHP 依赖（`php-fpm`、composer 包），但**不要删** `storage/` 与 `.env`——Go 版仍在使用它们。建议把目录整理为部署教程 §6 的布局，然后改 `--env/--base` 指向新位置。

## 5. 验证清单（切换后 24 小时内）

- [ ] `journalctl -u ixpm -f` 没有 error 级别日志
- [ ] 路由服务器仍能拉取配置（`/api/v4/router/server/bird2/standard` 等模板，`gen-config` 接口）
- [ ] MRTG/smokeping 仍能访问 `/grapher/*`
- [ ] `ixpm schedule:run -v` 跑一轮：IRRDB 更新、SNMP 轮询、PeeringDB/MANRS 同步无报错
- [ ] 成功导出 IXF 成员数据（`/api/v4/member-export/ixf`）
- [ ] 文档库旧文件可以下载；配线架端口旧文件可以下载
- [ ] API 脚本（如 IXP 参与、PeeringDB 同步）使用旧 API 密钥仍正常

## 6. 回滚

```bash
systemctl stop ixpm ixpm-scheduler
# nginx 改回 PHP 配置并 reload
systemctl reload nginx php8.2-fpm
# 恢复 crontab 中的 php artisan schedule:run
```

数据无需回滚——Go 版只做了和 PHP 版相同语义的写入。

## 7. 自定义模板 / skin 的处理

PHP 版常用 skin 覆盖路由器配置模板、邮件模板、页面片段。Go 版：

* **路由器配置模板**：位于 `internal/services/routercfg/templates.go`（Go `text/template`），变量名与 Foil 版一一对应（`.Ints`、`.Router`、`.Vlan`、`.CommunityDefs`…）。移植方法：把 skin 里的差异逐段搬到对应常量，`go test ./internal/services/routercfg/` 有与 PHP 输出逐字节比对的测试可作保护网。
* **邮件模板**：`internal/services/mail/`，纯文本/Markdown。
* **页面**：SPA 源码在 `web/src/`，样式 token 在 `web/src/index.css`（oklch 变量），可调整品牌色。

## 8. 已知差异与限制

* 未移植：验证套件的高级检查（`validator:run` 只覆盖核心项）、配线架 LoA 邮件发送、客户 Logo 上传、欢迎邮件、联系人/控制台服务器/客户设备的增删改页面、虚拟接口开通向导（仍通过 API v4 开通）。
* `SESSION_DRIVER=database` 不支持。
* SNMP 平台识别与上游 OSS_SNMP 相同（含其对部分 IOS-XE 字符串的正则缺陷——Go 版额外兼容了 `Version X, RELEASE` 写法）。
* 中文界面是 SPA 层翻译；API 返回的消息仍为英文。

## 9. 得到帮助

* 部署细节：[deployment.zh.md](deployment.zh.md)
* 对照工具：`tools/apicmp.py`（API）、`cmd/rendercmp`（路由器配置）、`tools/e2e/`（Playwright 端到端）
