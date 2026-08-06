# TaskHub

一个用 Go 编写的轻量任务看板（Kanban）应用。后端仅使用标准库 + 纯 Go 实现的 SQLite 驱动（无需 C 编译器），前端是一个不依赖任何框架的单页界面。整个应用编译成一个二进制文件就能跑。

## 功能

- 用户注册 / 登录（基于会话令牌的鉴权）
- 多块看板，每块看板下管理任务
- 任务状态流转：待办 / 进行中 / 已完成
- 优先级、截止日期、标签
- 仪表盘统计（看板数、各状态任务数）
- REST API + 网页界面，开箱即用

## 技术栈

| 部分 | 选型 |
| ---- | ---- |
| 语言 | Go 1.21+ |
| 数据库 | SQLite（modernc.org/sqlite，纯 Go，无 CGO） |
| Web | 标准库 `net/http` + 原生 JS 前端 |
| 认证 | 随机盐 SHA-256 密码哈希 + 会话令牌 |

## 目录结构

```
taskhub/
├── main.go              # 程序入口、参数解析、装配依赖
├── seed.go              # 首次启动写入演示数据
├── go.mod
├── web/                 # 前端静态资源
│   ├── index.html
│   ├── style.css
│   └── app.js
├── internal/
│   ├── model/           # 数据模型定义
│   ├── store/           # 数据访问层（SQLite 建表与 CRUD）
│   ├── service/         # 业务逻辑（认证、看板、任务规则）
│   └── api/             # HTTP 路由、中间件、处理器
└── README.md
```

## 快速开始

```bash
# 直接运行（会自动写入演示数据）
go run .

# 或者编译后运行
go build -o taskhub .
./taskhub
```

启动后访问 http://localhost:8080 。默认演示账号：

- 用户名：`demo`
- 密码：`demo123`

如果不想用演示数据，可以用参数关闭：

```bash
./taskhub -seed=false
```

常用参数：

| 参数 | 默认值 | 说明 |
| ---- | ---- | ---- |
| `-addr` | `:8080` | HTTP 监听地址 |
| `-db` | `taskhub.db` | SQLite 数据库文件路径 |
| `-seed` | `true` | 数据库为空时写入演示数据 |
| `-reset` | `false` | 启动前清空所有数据（不可逆），通常配合 `-seed` 重新写入演示数据 |

要彻底重新开始（清空用户、看板、任务、标签、会话），再写入一份全新的演示数据：

```bash
./taskhub -reset -seed
```

## 子命令

| 命令 | 说明 |
| ---- | ---- |
| `serve`（默认） | 启动 Web 服务，即 `./taskhub` |
| `version` | 打印版本号（构建时由 `-ldflags "-X main.Version=..."` 注入） |
| `stats` | 直接读 SQLite 打印看板/任务总览（无需启动 Web）：`./taskhub stats -db taskhub.db` |
| `due` | 列出未完成且有截止日期的任务，标注逾期/剩余天数：`./taskhub due -db taskhub.db` |
| `export` | 把数据库导出为 JSON 备份：`./taskhub export -db taskhub.db -o backup.json` |

导出示例：

```bash
./taskhub export -db taskhub.db -o taskhub-backup.json
```

总览统计示例：

```bash
./taskhub stats
# 输出：
# TaskHub 总览
#   看板数量 : 2
#   用户数量 : 1
#   任务总数 : 8
#   ├─ 待办   : 3
#   ├─ 进行中 : 2
#   └─ 已完成 : 3
#   完成率   : 37.5%
```

截止提醒示例：

```bash
./taskhub due
# 输出：
# 待办截止提醒（按到期时间）
#   [进行中] P3 实现用户登录接口  →  2026-08-07 (还有 1 天)
#   [进行中] P2 编写前端看板页面  →  2026-08-08 (还有 2 天)
#   [待办]   P2 补充单元测试用例  →  2026-08-10 (还有 4 天)
#   [待办]   P1 准备部署文档      →  2026-08-12 (还有 6 天)
```

备份文件包含 users / boards / tasks / tags / task_tags / sessions 全部原始数据，可用于迁移或审计。

构建时写入版本：

```bash
go build -ldflags "-X main.Version=v1.1.0" -o taskhub .
```

## REST API

所有写操作需要在请求头带上 `Authorization: Bearer <token>`（登录后返回），或携带 `session` Cookie。

| 方法 | 路径 | 说明 |
| ---- | ---- | ---- |
| POST | `/api/register` | 注册 `{username,email,password,display_name?}` |
| POST | `/api/login` | 登录 `{username,password}` |
| POST | `/api/logout` | 登出 |
| GET | `/api/boards` | 列出我的看板 |
| POST | `/api/boards` | 新建看板 `{name,color?}` |
| DELETE | `/api/boards/{id}` | 删除看板 |
| GET | `/api/tasks?board={id}&status=` | 列出任务（status 可选） |
| POST | `/api/tasks` | 新建任务 |
| PUT/PATCH | `/api/tasks/{id}` | 更新任务 |
| DELETE | `/api/tasks/{id}` | 删除任务 |
| POST | `/api/tasks/tags` | 给任务加标签 `{task_id,name,color?}` |
| GET | `/api/tasks/tags/{id}` | 列出任务标签 |
| GET | `/api/dashboard` | 仪表盘统计 |

新建任务的请求体示例：

```json
{
  "board_id": 1,
  "title": "实现登录页",
  "description": "用原生 JS 实现",
  "status": "todo",
  "priority": 3,
  "due_date": "2026-08-20"
}
```

## 运行测试

```bash
go test ./...
```

## 容器化部署

项目根目录提供了 `Dockerfile`，多阶段构建，最终镜像只有运行二进制和静态资源：

```bash
docker build -t taskhub .
docker run -d -p 8080:8080 -v $(pwd)/data:/app taskhub
```

数据文件 `taskhub.db` 会落在挂载的 `/app` 目录，重启不丢。

## 说明与边界

- 密码哈希使用随机盐 + SHA-256，适合本地 / 内网场景；若对外网公开部署，建议换成 bcrypt / argon2。
- 会话令牌有效期 7 天，存储于数据库。
- 这是面向学习和自用的实现，未包含速率限制、CSRF 防护等生产级加固。


最后更新：2026-08-06
