# Nginx 日志

您可以在浏览器中查看 Nginx 的访问日志和错误日志。实时跟踪日志无需任何设置。开启索引后，还可以搜索和筛选日志，查看流量图表和访客地图。

## 查找日志 {#find-a-log}

1. 打开 **Nginx 日志** > **日志列表**。
2. 选择 **访问日志** 或 **错误日志** 标签页。
3. 列表较长时，按 **名称** 或 **路径** 搜索。
4. 在日志所在行点击 **查看**。

列表包含配置中 `access_log` 和 `error_log` 指定的日志，以及 Nginx 的默认日志。**Nginx 日志** > **访问日志** 和 **Nginx 日志** > **错误日志** 会直接打开默认日志。在日志页面，可以用上方的选择框切换到其他文件。

## 实时跟踪日志 {#follow-a-log-live}

1. 打开日志。如果有多个视图，选择 **原始**。
2. 保持 **自动刷新** 开启，新的日志行会出现在底部。
3. 向上滚动可以加载更早的日志行。不在底部时，页面不会跳转到新的日志行。
4. 在 **过滤** 中输入内容，只显示匹配的日志行。过滤条件是正则表达式，区分大小写，只作用于已加载的日志行。

[只读用户](./user-roles)只能看到页面打开期间写入的日志行。更早的日志行、结构化视图和仪表盘仅限管理员使用。

## 开启索引 {#turn-on-indexing}

索引会占用 CPU、内存和磁盘空间。索引的大小最多约为日志的四分之一。

1. 打开 **Nginx 日志** > **日志列表**，点击 **启用高级索引**。
2. 如果对话框提示需要数据库，点击 **下载 GeoLite2 数据库** 并等待安装完成。没有数据库时无法点击 **启用索引**。
3. 点击 **启用索引**。

Nginx UI 会开始索引列表中的所有日志，包括轮转和压缩后的文件。**索引状态** 会显示进度。之后每 15 分钟读取一次新的日志行，请参阅 [IncrementalIndexInterval](./config-nginx-log#incrementalindexinterval)。

如果服务器无法下载数据库，可以把 `GeoLite2-City.mmdb` 复制到 `app.ini` 所在目录，或者在 `app.ini` 中设置 [IndexingEnabled](./config-nginx-log#indexingenabled)，这种方式不需要数据库。

## 搜索访问日志 {#search-an-access-log}

1. 打开一个访问日志。开启索引后，默认显示 **结构化** 视图。
2. 设置 **时间范围**，或在 **快速选择** 中选择。
3. 在 **全文搜索** 中输入搜索内容，或填写单个字段，例如 IP 地址、状态或请求路径。
4. 点击 **搜索**。

所有条件必须同时满足。以下搜索可以回答常见问题：

| 搜索 | 结果 |
|---|---|
| `status:5xx` | 以服务器错误结束的请求 |
| `ip:203.0.113.0/24 -status:200` | 某个网段中未成功的请求 |
| `path:/api/ rt:>1` | 耗时超过一秒的 API 请求 |
| `"GET /login" -ua:curl` | 包含该短语的请求，不含 curl 发出的请求 |

全部过滤条件请参阅[搜索语法](./config-nginx-log#search-syntax)。无法识别的过滤条件会按文本搜索，页面会提示是哪一部分。

表格上方的 **页面浏览量**、**独立访客** 和 **流量** 等数值统计的是全部搜索结果。点击列标题可以排序。

## 搜索错误日志 {#search-an-error-log}

1. 打开一个错误日志，选择 **结构化**。错误日志默认显示 **原始** 视图。
2. 在 **级别** 中选择一个或多个级别。
3. 设置时间范围，输入搜索内容，例如 `upstream timed out`，然后点击 **搜索**。

展开一行可以查看原始日志行。错误日志没有仪表盘。

## 查看流量图表和地图 {#see-traffic-charts-and-maps}

1. 打开一个访问日志，选择 **仪表盘**。
2. 选择 **日期范围**。页面默认显示索引中最近的一天。

仪表盘展示访问量、访客数、流量和每秒请求数，按小时和按天的图表，访问最多的十个 URL，以及浏览器、操作系统和设备。

地图按国家显示访客。在中文界面下，还可以切换到 **中国地图**，查看省份和城市。地理位置来自日志行被索引时所安装的数据库。更换数据库后，请对该日志点击 **重建**。请参阅 [IP 地理位置](./config-nginx-log#ip-location)。

要查看每台上游服务器的请求数、错误数和响应时间，请打开 **上游** > **上游流量**。这需要使用会记录上游服务器的日志格式，请参阅[上游流量](./config-nginx-log#upstream-traffic)。

## 查看单个站点的流量 {#see-the-traffic-of-one-site}

请为每个站点设置单独的日志，否则它的请求会与其他站点一起写入默认日志：

```nginx
server {
    server_name example.com;
    access_log /var/log/nginx/example.com.access.log;
    error_log  /var/log/nginx/example.com.error.log;
}
```

然后打开站点列表，在站点所在行点击 **分析**。此按钮在开启索引后出现，会打开该站点访问日志的仪表盘。

日志必须位于 Nginx UI 可以读取的目录中：默认日志所在的目录、Nginx 的 prefix 目录，以及 [LogDirWhiteList](./config-nginx#logdirwhitelist) 中的目录。

## 重建或关闭索引 {#rebuild-or-turn-off-the-index}

- 要重新索引一个日志，在它所在行点击 **重建**。
- 要重新索引所有日志，点击 **重建所有索引**。这会先删除整个索引，因此在完成之前搜索结果不完整。
- 要停止索引，点击 **禁用高级索引**。索引文件会保留。如需释放空间，请在此之后删除 [IndexPath](./config-nginx-log#indexpath) 目录。

## 故障排查 {#troubleshooting}

| 问题 | 解决方法 |
|---|---|
| 列表中没有某个日志，或页面提示 `the log path is not under the paths in settings.NginxSettings.LogDirWhiteList` | 日志必须位于允许的目录中，请参阅 [LogDirWhiteList](./config-nginx#logdirwhitelist)，并且必须是普通文件。像官方 Nginx 容器镜像那样链接到 `/dev/stdout` 的日志无法读取，请参阅[容器中的日志](./config-nginx-log#logs-in-containers)。 |
| **索引状态** 为 **错误** | 将鼠标悬停在状态上查看原因，然后点击 **重建**。 |
| 搜索结果中缺少新的日志行 | 它们会在下一次索引时加入。要查看当前的日志行，请使用 **原始** 视图。 |
| **未找到该站点的有效访问日志路径** | 站点关闭了日志，或其日志不是允许目录中的普通文件。 |
| 索引占用过多内存 | 将 [MaxConcurrentIndexTasks](./config-nginx-log#maxconcurrentindextasks) 设为 `1`。 |

## 相关内容 {#related}

- [Nginx 日志设置](./config-nginx-log)
- [流量情报](./traffic-inspection)，无需日志文件即可记录请求
- [Logrotate](./config-logrotate)
- [Upstream 分组](./upstreams)
