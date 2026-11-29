# IXP Manager（Go 版）部署教程

本文介绍如何把 Go 版 IXP Manager 从零部署到一个全新环境。如果你已经有一套 PHP 版 IXP Manager 并想切换到 Go 版，请直接阅读 [《从 PHP 版迁移》](migration-from-php.zh.md)。

> 全文以 Debian 12 / Ubuntu 22.04 为例，其它发行版只需替换包管理命令。

---

## 1. 它是什么、和 PHP 版的关系

| | PHP 版（上游 v7.4.1） | Go 版（本项目） |
|---|---|---|
| 运行时 | PHP 8.2 + FPM + Nginx/Apache + Composer | **单个 Go 二进制**（内嵌前端） |
| 数据库 | MySQL/MariaDB（Doctrine 迁移） | **同一套表结构**，原样读写 |
| Web 界面 | Foil 模板（Bootstrap 3） | React + shadcn/ui（英文 / 简体中文） |
| 定时任务 | Laravel Scheduler（`php artisan schedule:run`） | `ixpm schedule:run` |
| 配置 | `.env` + `config/*.php` | **同一份 `.env`**（键名兼容） |
| 文件存储 | `storage/`（文档库、配线架文件、会话） | 同一目录结构 |

关键点：**Go 版不包含数据库迁移**。它期望表结构已经处于 v7.4.1 的状态——要么来自现有的 PHP 安装，要么用上游 PHP 工具链初始化一次（见第 4 步）。

## 2. 系统要求

* Linux x86_64（其它 Go 支持的平台也可自行编译）
* **MySQL ≥ 5.7 或 MariaDB ≥ 10.3**（utf8mb3/utf8mb4，与上游一致）
* 反向代理（Nginx/Caddy）负责 TLS
* 可选外部工具：
  * `bgpq3` 或 `bgpq4` — IRRDB（AS-SET / 前缀）更新
  * MRTG / SmokePing / sFlow（`sflowtool`）— 流量图后端
  * Bird's Eye — Looking Glass 与路由诊断
  * `arping`、`ping` — 诊断套件

构建机需要：Go ≥ 1.21、Node.js ≥ 20（带 npm）。

## 3. 获取并构建

```bash
git clone https://github.com/<你的组织>/ixp-manager-go.git
cd ixp-manager-go
make build          # npm ci → vite build → go build → bin/ixpm
```

产物是 `bin/ixpm`（前端已嵌入二进制）。也可以直接下载 Release 中的二进制。

```bash
./bin/ixpm --version
./bin/ixpm --help
```

## 4. 准备数据库

### 4.1 已有 PHP 安装

什么都不用做——Go 版直接使用同一个库。

### 4.2 全新安装

两种方式任选其一：

**方式 A：用上游 PHP 工具链初始化（推荐，和上游完全一致）**

```bash
git clone https://github.com/inex/IXP-Manager.git /tmp/ixp-php && cd /tmp/ixp-php
# 用官方文档的方式跑一遍迁移（需要 PHP 8.2 与 composer）：
composer install --no-dev
cp .env.example .env && 编辑 DB_* 与 APP_KEY
php artisan key:generate
php artisan migrate:fresh --force
```

**方式 B：导入本仓库附带的结构转储**

`tools/php-ixpm/schema.sql` 是对上游迁移跑完之后 `mysqldump --no-data` 得到的结构（v7.4.1）：

```bash
mysql -u root -e "CREATE DATABASE ixp CHARACTER SET utf8 COLLATE utf8_unicode_ci;"
mysql -u root ixp < tools/php-ixpm/schema.sql
```

### 4.3 初始化基础数据

创建 IXP 自身（基础设施、客户、VLAN、机柜、管理员用户等）：

```bash
bin/ixpm --env /etc/ixpmanager/.env ixp-manager:setup-wizard \
  --ixp-shortname=DIX --asn=65501 \
  --admin-username=admin --admin-email=admin@example.net --admin-name="IXP Admin" \
  --echo-password --skip-confirm
```

然后登录 Web 界面补齐交换机、路由器、客户和接口；或者用 API v4 脚本导入。

## 5. 配置文件 `.env`

与上游 Laravel 的 `.env` **同名同义**。Go 版读取的最小集合：

```ini
APP_URL=https://ixp.example.net
APP_ENV=production
APP_KEY=base64:<32 字节随机数的 base64，openssl rand -base64 32>
APP_DEBUG=false

DB_HOST=127.0.0.1
DB_PORT=3306
DB_DATABASE=ixp
DB_USERNAME=ixp
DB_PASSWORD=********

# 会话（默认 file 驱动，文件位于 <base>/storage/framework/sessions）
SESSION_DRIVER=file
SESSION_LIFETIME=120
SESSION_SECURE_COOKIE=true
SESSION_HTTP_ONLY=true

# 双因素认证
2FA_ENABLED=true
2FA_ENFORCE_FOR_USERS=3      # 3 = 强制超级用户，0 = 不强制

# 邮件
MAIL_MAILER=smtp
MAIL_HOST=smtp.example.net
MAIL_PORT=587
MAIL_FROM_ADDRESS=ixp@example.net
IDENTITY_NAME="Dutch Internet Exchange"
IDENTITY_EMAIL=ixp@example.net

# 流量图后端（mrtg | smokeping | sflow，可组合）
GRAPHER_BACKENDS=mrtg

# IRRDB
IXP_IRRDB_BGPQ3_PATH=/usr/bin/bgpq4
IXP_IRRDB_DEFAULT_MAXPREFIXES=250
```

常用可选项：

| 变量 | 说明 |
|---|---|
| `IXP_API_RIR_PASSWORD`、`IXP_API_RIR_EMAIL_TO`、`IXP_RIPE_API_KEY` | RIR 对象生成：邮件收件人 / RIPE REST API 密钥 |
| `ATLAS_MEASUREMENT_KEY` | RIPE Atlas 测量 API 密钥 |
| `HELPDESK_BACKEND=zendesk` + `HELPDESK_ZENDESK_SUBDOMAIN/TOKEN/EMAIL` | Zendesk 工单集成 |
| `IXP_RESELLER_ENABLED` | 转售商模式 |
| `IXP_SNMP_ALLOWED_INTERFACE_TYPES` | SNMP 轮询允许的 ifType，默认 `6,135,136` |
| `IXP_FE_FRONTEND_DISABLED_*` | 关闭某功能模块（`DOCRESTORE`、`LOOKING_GLASS`、`PEERING_MANAGER`…，与上游同名） |
| `IXP_FE_CUSTOMER_NAME_FORMAT` | 客户名称显示格式（如 `%a - %n`） |
| `UNSECURED_API_ACCESS` | 是否提供免 CSRF 的 `/api/v4` 旧式访问方式（仅兼容旧脚本，默认 false） |

完整列表见 `internal/config/config.go`（每个键都有注释，与上游 `config/*.php` 一一对应）。

## 6. 目录与权限

以 `--env` 所在目录为 **base 目录**（可用 `--base` 覆盖）。Go 版只在该目录下写文件：

```
/opt/ixpmanager/
├── .env
├── bin/ixpm
├── public/logos/            ← 客户徽标上传目录，必须可写（设置页会写 .env，.env 也需可写）
└── storage/                 ← 必须可写（运行用户）
    ├── framework/sessions/  会话文件
    ├── docstore/            公共/成员文档
    ├── docstore_customers/  成员专属文档
    └── files/ppp/…          配线架端口文件（分片存储）
```

```bash
useradd --system --home /opt/ixpmanager --shell /usr/sbin/nologin ixpm
mkdir -p /opt/ixpmmanager/storage/framework/sessions /opt/ixpmmanager/public/logos
chown -R ixpm:ixpm /opt/ixpmmanager/storage /opt/ixpmmanager/public/logos
chmod 750 /opt/ixpmmanager/storage /opt/ixpmmanager/public/logos
# MAIL_MAILER=log for test environments (mail is only logged, not sent)


## 6.4 邮件列表与静态内容（可选）

* **邮件列表订阅**（成员资料页）：设置 `MAILINGLISTS_ENABLED=true`，并用 `MAILINGLISTS_LISTS`（JSON 数组，
  字段 `name`/`desc`/`email`/`archive`，`name` 即列表句柄）或在 `<base>/config/mailinglists.json` 定义列表；
  Mailman 命令路径可用 `MAILINGLISTS_MAILMAN_LIST_MEMBERS` / `_ADD_MEMBERS` / `_REMOVE_MEMBERS` 覆盖。
  同步脚本：`bin/ixpm mailing-list:sync-script --sh`。
* **静态内容页**：把 `<base>/public/content/0/<page>.html` 放进去即可通过 `/public-content/<page>` 访问
  （登录用户按权限级别使用 `/content/{priv}/{page}`）；未提供时 `/public-content/support` 使用内置默认页。

## 7. 运行

### 7.1 手动

```bash
bin/ixpm --env /opt/ixpmanager/.env serve --listen 127.0.0.1:8000
curl -s http://127.0.0.1:8000/health      # {"status":"ok"}
```

`--api-only` 可关闭 Web 界面只提供 API。

### 7.2 systemd

`/etc/systemd/system/ixpm.service`：

```ini
[Unit]
Description=IXP Manager (Go)
After=network.target mariadb.service

[Service]
Type=simple
User=ixpm
Group=ixpm
WorkingDirectory=/opt/ixpmanager
ExecStart=/opt/ixpmanager/bin/ixpm --env /opt/ixpmanager/.env serve --listen 127.0.0.1:8000
Restart=always
RestartSec=3
NoNewPrivileges=true
ProtectSystem=strict
ReadWritePaths=/opt/ixpmmanager/storage /opt/ixpmmanager/public/logos /opt/ixpmmanager/.env
PrivateTmp=true

[Install]
WantedBy=multi-user.target
```

`/etc/systemd/system/ixpm-scheduler.service`（替代 Laravel 的 cron 调度器）：

```ini
[Unit]
Description=IXP Manager (Go) scheduler
After=ixpm.service

[Service]
User=ixpm
WorkingDirectory=/opt/ixpmanager
ExecStart=/opt/ixpmanager/bin/ixpm --env /opt/ixpmanager/.env schedule:run --work
Restart=always

[Install]
WantedBy=multi-user.target
```

也可以不用常驻模式而用 cron：`* * * * * ixpm /opt/ixpmanager/bin/ixpm --env /opt/ixpmanager/.env schedule:run -q`。

```bash
systemctl daemon-reload && systemctl enable --now ixpm ixpm-scheduler
```

### 7.3 Nginx 反向代理

```nginx
server {
    listen 443 ssl http2;
    server_name ixp.example.net;
    ssl_certificate     /etc/ssl/ixp/fullchain.pem;
    ssl_certificate_key /etc/ssl/ixp/privkey.pem;

    client_max_body_size 64m;     # 文档库上传
    proxy_read_timeout 120s;      # 路由配置生成 / 诊断可能较慢

    location / {
        proxy_pass http://127.0.0.1:8000;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
server { listen 80; server_name ixp.example.net; return 301 https://$host$request_uri; }
```

## 8. 首次登录与安全

1. 浏览器打开 `https://ixp.example.net`，右上角可切换 **English / 中文**（会记住选择）。
2. 超级用户默认被强制启用双因素认证（`2FA_ENFORCE_FOR_USERS=3`），按提示用 Google Authenticator / 1Password 等扫码。
3. API 访问：`我的账户 → API 密钥` 创建，请求头 `X-IXP-Manager-API-Key: ixpm_<id>_…`（与 PHP 版格式相同，旧密钥继续有效）。
4. 忘记管理员密码：`bin/ixpm user:set-password <用户名>`；2FA 锁定：`bin/ixpm user:reset-2fa-lockout <用户名>`。

## 9. 日常任务

| 任务 | 命令 |
|---|---|
| 更新 IRRDB（AS-SET / 前缀） | `irrdb:update-asn-db`、`irrdb:update-prefix-db` |
| SNMP 轮询交换机 | `switch:snmp-poll [交换机名]` |
| 生成路由器配置 | `router:generate-configuration <handle>` |
| 生成 RIR 对象 | `rir:generate-object <模板> [--send-email|--update-ripe-db]` |
| 系统自检 | `validator:run` |
| 邮件测试 | `utils:smtp-mail-test` |
| 调度器（每分钟） | `schedule:run`（IRRDB、SNMP、PeeringDB/MANRS 同步、Atlas、日志清理等都在这里） |

调度器的任务表见 `internal/cli/schedule.go`，与上游 `Console\Kernel` 对应。

## 10. 升级

```bash
cd /opt/ixpmanager && ./bin/ixpm --version     # 记下旧版本
systemctl stop ixpm ixpm-scheduler
cp bin/ixpm bin/ixpm.bak
# 拉取新版本并 make build，或直接替换二进制
systemctl start ixpm ixpm-scheduler && curl -s http://127.0.0.1:8000/health
```

**注意**：如果新版本依赖更新的数据库表结构（上游新增迁移），你需要先用上游 PHP 工具链执行迁移，再运行新二进制。Go 版目前对应 v7.4.1 的表结构。

## 11. 排错

* 日志输出到 stderr（`journalctl -u ixpm -f`），请求日志为 `level=INFO msg=http …`。
* 登录返回 401 且提示 2FA：账户被强制 2FA 但未配置，先在界面完成绑定；或 `user:reset-2fa-lockout`。
* 文档库/配线架文件上传 500：检查 `storage/` 权限与 `client_max_body_size`。
* SNMP 轮询失败：`switch:snmp-poll <名> --log` 查看；可用 `go run ./tools/snmpsim -listen 127.0.0.1:161 -platform cisco-xe -ports 48` 起一台模拟交换机做演练。
* Looking Glass / 诊断空白：确认 Bird's Eye 地址已配置在路由器记录上且 Go 进机能访问。
