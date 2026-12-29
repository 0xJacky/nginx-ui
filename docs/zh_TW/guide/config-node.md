# 節點

Name、ICPNumber 和 PublicSecurityNumber 也可以在 **偏好設定** > **節點** 中修改，其他選項在那裡唯讀。

## Name
- 類型：`string`
- 版本：`>= v2.0.0-beta.37`

本機的名稱，顯示在側邊欄頂部的節點切換器中。留空時顯示為 **本機**。

## Secret
- 類型：`string`
- 版本：`>= v2.0.0-beta.37`

其他 Nginx UI [將本機新增為節點](./nodes-and-namespaces#add-a-node)時需要的金鑰，在 **偏好設定** > **節點** 中顯示為 **節點金鑰**。

透過 `X-Node-Secret` 請求標頭傳送它，還可以在不使用密碼的情況下存取 Nginx UI API。請像管理員密碼一樣保管它。

## SkipInstallation
- 類型：`boolean`
- 預設值：`false`
- 版本：`>= v2.0.0-beta.37`

設定為 `true` 可以略過安裝精靈。
當您希望使用相同的設定檔或環境變數將 Nginx UI 部署到多個伺服器時，這非常有用。

如果略過安裝，並且沒有設定 `App.JwtSecret` 和 `Node.Secret`，
Nginx UI 會為這兩個選項各產生一個隨機的 UUID 值。

在未使用過的資料庫中建立[預定義使用者](./env#predefined-user)時，Nginx UI 也會像安裝精靈一樣開啟 `Auth.MFARequired`。
設定 `NGINX_UI_AUTH_MFA_REQUIRED=false` 可以關閉；共用 `app.ini` 中的 `MFARequired = false` 無法關閉此項。

## UpgradeChannel
- 類型：`string`
- 預設值：空，等同於 `stable`
- 可選值：`stable`、`prerelease`、`dev`
- 版本：`>= v2.6.1`

開啟 **系統** > **升級** 時選取的[發布通道](./upgrade#release-channels)。Nginx UI 會將您上次升級使用的通道儲存在這裡。

## ICPNumber
- 類型：`string`
- 預設值：空
- 版本：`>= v2.0.0-beta.42`

顯示在頁尾的 ICP 備案編號。僅在網站託管於中國大陸時需要。

## PublicSecurityNumber
- 類型：`string`
- 預設值：空
- 版本：`>= v2.0.0-beta.42`

顯示在頁尾的公安備案編號。僅在網站託管於中國大陸時需要。
