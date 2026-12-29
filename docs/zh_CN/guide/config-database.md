# Database

## Name

- 类型：`string`
- 默认值：`database`
- 版本：`>= v2.0.0-beta.37`

此选项用于设置 Nginx UI 的 SQLite 数据库名称，不含扩展名。数据库文件与 `app.ini` 位于同一目录，默认为 `database.db`。

修改名称后，Nginx UI 会以一个新的空数据库启动。如需保留数据，请先停止 Nginx UI 并重命名数据库文件。
