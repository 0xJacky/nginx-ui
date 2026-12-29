# Logrotate

**logrotate** 用於輪替、壓縮和刪除日誌檔案，避免日誌佔滿磁碟。

如果 Nginx UI 直接執行在主機上，通常不需要設定本節：大多數 Linux 發行版已經定時執行 logrotate。Docker 容器中沒有這樣的排程，因此需要在容器中啟用此選項。啟用後，Nginx UI 會按您設定的間隔執行命令。

您可以在 **偏好設定** > **Logrotate** 中修改 **啟用 Logrotate** 和 **間隔**。

## Enabled

- 類型：`bool`
- 預設值：`false`

此選項用於啟用 Nginx UI 的 logrotate 排程任務。

## CMD

- 類型：`string`
- 預設值：`logrotate /etc/logrotate.d/nginx`

此選項用於設定 Nginx UI 執行的命令，只能在 `app.ini` 中或透過環境變數 `NGINX_UI_LOGROTATE_CMD` 修改。

## Interval

- 類型：`int`
- 預設值：`1440`

此選項用於設定兩次執行之間的間隔，單位為分鐘，最小值為 `1`。
