# TaskHub

团队进度到底卡在哪了？别再开 8 个群聊、刷 5 个表格、最后还是靠@所有人喊"谁把那事做了"了。

TaskHub 是个轻量任务看板（Kanban）：一块看板、几张任务卡、待办/进行中/已完成三栏拖一拖，谁该干啥一目了然。后端是纯 Go 写的 SQLite（没有 CGO、不用装数据库），前端是不依赖框架的单页，整个东西编译成一个二进制就能跑，不折腾。

## 有啥

- 注册 / 登录（基于会话令牌，自己用够用）
- 多块看板，每块下面管任务
- 状态流转：待办 / 进行中 / 已完成
- 优先级、截止日期、标签一个不少
- 仪表盘统计看板数和各状态任务数
- REST API + 网页界面都有
- **实时协作**：谁改了任务，同看板的其他人页面不用刷新立刻看到（SSE 推送）
- **活动审计**：每块看板都有一条操作流水——谁、啥时候、新建/改/删了啥，全程留痕
- **只读分享**：看板能生成一个公开链接，别人凭链接能看不能改，把个人看板变成可分享的协作面板

## 技术栈

| 部分 | 选型 |
| ---- | ---- |
| 语言 | Go 1.21+ |
| 数据库 | SQLite（modernc.org/sqlite，纯 Go，无 CGO） |
| Web | 标准库 `net/http` + 原生 JS 前端 |
| 认证 | 随机盐 SHA-256 密码哈希 + 会话令牌 |

## 跑起来

```bash
go run .          # 自动写入演示数据
# 或者
go build -o taskhub .
./taskhub
```

开浏览器进 http://localhost:8080 。演示账号：`demo` / `demo123`。

不想看演示数据：

```bash
./taskhub -seed=false
```

常用参数：

| 参数 | 默认值 | 说明 |
| ---- | ---- | ---- |
| `-addr` | `:8080` | HTTP 监听地址 |
| `-db` | `taskhub.db` | SQLite 文件路径 |
| `-seed` | `true` | 库空时写演示数据 |
| `-reset` | `false` | 启动前清空所有数据（不可逆），通常配 `-seed` 重写一份 |

彻底重来：

```bash
./taskhub -reset -seed
```

## 命令行的几个小工具

除了开网页，还能直接在终端里看数据，不用起服务：

```bash
./taskhub stats -db taskhub.db     # 看板/任务总览
./taskhub due   -db taskhub.db     # 列有截止日期的未完成任务，标逾期/剩余天数
./taskhub export -db taskhub.db -o backup.json   # 导出 JSON 备份
./taskhub version                  # 版本号
```

`stats` 长这样：

```
TaskHub 总览
  看板数量 : 2
  用户数量 : 1
  任务总数 : 8
  ├─ 待办   : 3
  ├─ 进行中 : 2
  └─ 已完成 : 3
  完成率   : 37.5%
```

`due` 长这样：

```
待办截止提醒（按到期时间）
  [进行中] P3 实现用户登录接口  →  2026-08-07 (还有 1 天)
  [进行中] P2 编写前端看板页面  →  2026-08-08 (还有 2 天)
  [待办]   P2 补充单元测试用例  →  2026-08-10 (还有 4 天)
```

构建时塞版本号：

```bash
go build -ldflags "-X main.Version=v1.1.0" -o taskhub .
```

## REST API

写操作请求头带 `Authorization: Bearer <token>`（登录后给）或 `session` Cookie。

| 方法 | 路径 | 说明 |
| ---- | ---- | ---- |
| POST | `/api/register` | 注册 `{username,email,password,display_name?}` |
| POST | `/api/login` | 登录 `{username,password}` |
| POST | `/api/logout` | 登出 |
| GET | `/api/boards` | 我的看板 |
| POST | `/api/boards` | 新建看板 `{name,color?}` |
| DELETE | `/api/boards/{id}` | 删看板 |
| GET | `/api/tasks?board={id}&status=` | 列任务 |
| POST | `/api/tasks` | 新建任务 |
| PUT/PATCH | `/api/tasks/{id}` | 更新任务 |
| DELETE | `/api/tasks/{id}` | 删任务 |
| POST | `/api/tasks/tags` | 任务加标签 `{task_id,name,color?}` |
| GET | `/api/tasks/tags/{id}` | 列任务标签 |
| GET | `/api/dashboard` | 仪表盘统计 |
| GET | `/api/stream?board={id}` | SSE 实时事件流（任务变更/活动推送） |
| GET | `/api/boards/activities?board={id}&limit=` | 看板活动流（最近操作） |
| POST | `/api/boards/share` | 生成只读分享 `{board,enable}` |
| DELETE | `/api/boards/share` | 关闭分享 `{board}` |
| GET | `/share/{token}` | 凭 token 只读访问看板（无需登录） |

建任务请求体示例：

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

## 容器化部署

根目录有 `Dockerfile`，多阶段构建，最终镜像只有二进制和静态资源：

```bash
docker build -t taskhub .
docker run -d -p 8080:8080 -v $(pwd)/data:/app taskhub
```

`taskhub.db` 落在挂载的 `/app`，重启不丢。

## 实时协作和活动审计是咋实现的

看板的痛点不是"能记任务"，而是"好几个人同时看一块板时，彼此的改动得看得见"。TaskHub 用两个东西解决：

- **实时推送（SSE）**：前端打开看板时挂一条 `/api/stream?board=ID` 的长连接。谁在这块板上增删改了任务，后端通过广播器把事件推给同板的其它在线连接，对端收到后自动刷新看板和活动流。比轮询省流量，比 WebSocket 轻——看板这种单向广播场景 SSE 刚好够。
- **活动流**：每次写操作（建看板、建/改/删任务、加标签、状态流转）都会落一条记录到 SQLite 的 `activities` 表——谁干的、啥类型、针对哪个对象、一行人话描述。侧边栏实时滚动，也能用 `/api/boards/activities` 拉历史。

分享只读链接时，公开页面只能 `GET /share/{token}` 看板+任务快照，任何写接口都不暴露，token 随时能在看板里一键关闭。

## 说清楚边界

- 密码用随机盐 + SHA-256，适合本地 / 内网。要对外网公开，建议换 bcrypt / argon2
- 会话令牌有效期 7 天，存数据库
- 面向学习和自用，没做速率限制、CSRF 防护那套生产级加固
