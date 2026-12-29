# 憑證遷移指南

憑證頒發機構（CA）與 CA/Browser Forum 的規則持續在變動。有些變動會讓憑證直接無法續期，有些則需要在生效前調整設定。Nginx UI
會以已知的變動逐一檢查它管理的憑證，每項適用的變動都會列為一則**建議**，並說明處理方式。

## 在哪裡查看 {#where-to-find-it}

- **憑證列表**：**需要處理**篩選會列出至少有一則建議的憑證，遷移指南則列出所有建議與修復方式。針對節點本身的建議（例如續期門檻）也會顯示在這裡。
- **憑證編輯器**：顯示該憑證的建議。
- **通知**：每則新建議只會通知一次，請見[通知](#notifications)。
- **命令列**：`nginx-ui cert audit` 與 `nginx-ui ctl certificates audit`，請見[命令列](#command-line)。

每則建議都有嚴重程度與狀態：

| 嚴重程度 | 意義 |
| --- | --- |
| 錯誤 | 憑證已經無法續期。 |
| 警告 | 憑證目前仍可使用，但需要在變動生效前或憑證到期前處理。 |

變動已生效的建議顯示為**已生效**；尚未生效的顯示為**即將生效**，並附上生效日期。

## 檢查範圍 {#what-is-checked}

只會檢查 Nginx UI 透過 ACME 簽發的憑證，也就是由它自行申請與續期的憑證。上傳或匯入的憑證、自簽憑證，以及從其他節點同步而來的憑證都不會檢查，因為
Nginx UI 不負責續期它們。

| 建議 | 嚴重程度 | 修復方式 |
| --- | --- | --- |
| [不再簽發 OCSP Must-Staple](#must-staple-unsupported) | 錯誤 | 一鍵修復 |
| [Buypass 已停止簽發憑證](#ca-discontinued) | 錯誤 | 引導修復 |
| [自動續期已關閉](#auto-renewal-disabled) | 警告 | 一鍵修復 |
| [不再簽發用戶端驗證用途](#client-auth-eku-removed) | 警告 | 手動處理 |
| [DNS-01 驗證無法使用](#validation-unavailable) | 警告 | 引導修復 |
| [續期門檻對較短的有效期而言過長](#renewal-interval-too-long) | 警告 | 引導修復 |
| [憑證簽發後過早續期](#renew-after-issuance-too-short) | 警告 | 引導修復 |

## 不再簽發 OCSP Must-Staple {#must-staple-unsupported}

**影響範圍**：由 Let's Encrypt 簽發、且開啟了 **OCSP 強制裝訂** 的憑證。

**原因**：自 2025-05-07 起，Let's Encrypt 會拒絕所有要求 OCSP Must-Staple 的新訂單與續期請求，錯誤訊息為
`OCSP must-staple extension is no longer available`。Let's Encrypt 的 OCSP 服務已於 2025-08-06 終止。詳見
[Let's Encrypt 的公告](https://letsencrypt.org/2024/12/05/ending-ocsp/)。

**處理方式**：點選**關閉並重新簽發**，為該憑證關閉 OCSP Must-Staple 並重新簽發。在命令列中，`nginx-ui cert fix --cert <憑證> --rule must_staple_unsupported`
只會關閉該選項。目前使用中的憑證在重新簽發前仍帶有此擴充，因此之後請在憑證編輯器中點選**立即續期**。

**若忽略**：每次續期都會失敗，憑證最終會到期。

## Buypass 已停止簽發憑證 {#ca-discontinued}

**影響範圍**：ACME 帳戶使用 Buypass ACME 目錄（正式或測試環境）的憑證。

**原因**：Buypass 已停止簽發 TLS 憑證，最後一批憑證於 2025-10-31 簽發，其 ACME 目錄現在會回應 `404`。詳見
[Buypass 的公告](https://www.buypass.com/products/tls-ssl-certificates/discontinues-issuance-of-tls-ssl-certificates)。

**處理方式**：點選**更換 ACME 使用者**開啟憑證，選擇其他 CA 的 ACME 帳戶（若尚未建立，請先在**憑證 > ACME 使用者**中新增），再點選**立即續期**。

**若忽略**：每次續期都會失敗，憑證最終會到期。

## 自動續期已關閉 {#auto-renewal-disabled}

**影響範圍**：由您關閉了自動續期的憑證。以下情況不會回報：

- 因所屬網站設定被停用而暫停的續期，它們會在設定重新啟用後恢復；
- 由 Nginx UI 自行關閉的續期：已刪除的 [Ingress](./ingress.md) 的憑證、被另一種金鑰類型的憑證取代的 Ingress
  憑證，以及被匯入的現有檔案覆寫的憑證。重新開啟這類續期，會續期一張已無人使用的憑證，或覆寫匯入的檔案。

Nginx UI 從引入這些建議的版本開始記錄續期是由誰關閉的。在此之前由它自行關閉的續期，會和您自己關閉的續期一樣被回報。如果這類憑證不需要續期，可以[忽略該建議](#ignoring-advisories)或刪除憑證。

**原因**：憑證有效期越來越短，手動續期的憑證需要越來越頻繁地續期：

- CA/Browser Forum 規定的憑證最長有效期：自 2026-03-15 起為 200 天，自 2027-03-15 起為 100 天，自 2029-03-15 起為 47 天。
- Let's Encrypt 憑證的預設有效期將於 2027-02-10 改為 64 天，2028-02-16 改為 45 天。詳見 Let's Encrypt 的
  [即將推出的功能](https://letsencrypt.org/upcoming-features/)與[憑證設定檔](https://letsencrypt.org/docs/profiles/)。

**處理方式**：點選**開啟自動續期**（或執行 `nginx-ui cert fix --cert <憑證> --rule auto_renewal_disabled`），重新開啟自動續期。

**若忽略**：每次憑證到期前都必須自行手動續期。

## 不再簽發用戶端驗證用途 {#client-auth-eku-removed}

**影響範圍**：由 ZeroSSL、Let's Encrypt 或 Google Trust Services 簽發，且被網站或 Stream 設定透過 `proxy_ssl_certificate`、
`grpc_ssl_certificate` 或 `uwsgi_ssl_certificate` 作為用戶端憑證提供給上游的憑證。建議中會列出相關設定，並說明目前的憑證是否仍帶有用戶端驗證用途。

**原因**：這些 CA 已不再簽發帶有 TLS Client Authentication 延伸金鑰用途（EKU）的憑證：

| CA | 起始時間 |
| --- | --- |
| ZeroSSL | 2025-10-14（[公告](https://help.zerossl.com/hc/en-us/articles/30908943042077)） |
| Let's Encrypt | 2026-02-11（[公告](https://letsencrypt.org/2025/05/14/ending-tls-client-authentication/)） |
| Google Trust Services | 自 2026-04-13 當週起拒絕要求此用途的 CSR（[公告](https://developers.google.com/public-key-infrastructure/updates/may2025-clientauth)） |

因此下次續期取得的憑證只能用於伺服器驗證，會驗證用戶端憑證的上游可能拒絕它。

**處理方式**：這需要在 Nginx UI 之外處理。申請一張專門用於用戶端驗證的憑證，例如由上游信任的私有 CA 簽發，再將建議中列出的指令改為指向這張憑證。憑證不再被當作用戶端憑證使用後，這則建議就會消失。

**若忽略**：下次續期後，連往這些上游的連線可能失敗。

## DNS-01 驗證無法使用 {#validation-unavailable}

**影響範圍**：DNS 認證已被刪除或從未設定的 DNS-01 憑證，以及其 DNS 供應商沒有任何已安裝並啟用的外掛提供的 DNS-01 憑證（例如
[DNS-01 外掛](./config-plugin.md#dns-01-plugin)被停用或移除）。HTTP-01 憑證不在檢查範圍內。

**原因**：每次續期都會重新驗證網域，無法完成驗證的憑證就無法續期。CA 沿用先前驗證結果的期限也在縮短，詳見 Let's Encrypt 的
[即將推出的功能](https://letsencrypt.org/upcoming-features/)。

**處理方式**：若是認證缺失，先視需要新增一個（**開啟 DNS 認證**），再於憑證編輯器中選擇它並儲存。若是供應商缺失，點選**開啟外掛**，安裝並啟用提供該供應商的外掛。

**若忽略**：下次續期會失敗。

## 續期門檻對較短的有效期而言過長 {#renewal-interval-too-long}

**影響範圍**：這則建議針對節點，而非某張憑證。當節點上有使用預設設定檔的 Let's Encrypt 憑證，且
[憑證續期門檻](./config-cert.md#certrenewalinterval)（`RenewalInterval`）超過即將實施的 Let's Encrypt 有效期的一半時，就會回報。它會在新有效期生效前 90 天出現。

**原因**：Let's Encrypt 憑證的預設有效期將於 2027-02-10 改為 64 天，2028-02-16 改為 45 天（詳見 Let's Encrypt 的
[即將推出的功能](https://letsencrypt.org/upcoming-features/)與[憑證設定檔](https://letsencrypt.org/docs/profiles/)）。門檻是開始續期時憑證剩餘的有效天數，因此門檻超過有效期的一半時，憑證在有效期還沒過半時就會續期。預設的 30 天適用於 64 天的憑證，但不適用於 45 天的憑證。

**處理方式**：在**偏好設定 > 證書**中調低**憑證續簽門檻**（或修改 `app.ini` 中 `[cert]` 區段的 `RenewalInterval`），最多為新有效期的一半：64 天的憑證為 32 天，45 天的憑證為 22 天。

**若忽略**：憑證續期會比實際需要更頻繁。這則建議只能以「所有憑證」的範圍忽略，無法針對單張憑證忽略。

## 憑證簽發後過早續期 {#renew-after-issuance-too-short}

**影響範圍**：這則建議針對節點，而非某張憑證。當 [`RenewAfterIssuanceDays`](./config-cert.md#renewafterissuancedays) 設定為小於 7 天，且節點上有自動續期的
Let's Encrypt 憑證時，就會回報。使用 `shortlived` 設定檔的憑證不受該選項影響，因此不計入。

**原因**：Let's Encrypt [在 7 天內最多為同一組網域簽發 5 張憑證](https://letsencrypt.org/docs/rate-limits/#new-certificates-per-exact-set-of-identifiers)，之後每 34 小時才多允許一張。每天續期會超出這個限制；每隔幾天續期，則幾乎沒有餘裕留給重試、手動重新簽發，以及申請同一張憑證的其他節點。

**處理方式**：在**偏好設定 > 證書**中將**簽發後續簽**（或 `app.ini` 中 `[cert]` 區段的 `RenewAfterIssuanceDays`）設定為至少 7 天，或設定為 `0`，只依剩餘有效期續期。

**若忽略**：Let's Encrypt 可能拒絕續期。Nginx UI 會在 12 小時後重試，期間使用中的憑證仍然有效。這則建議只能以「所有憑證」的範圍忽略，無法針對單張憑證忽略。

## 批次替換網站的憑證 {#replace-on-sites}

續期憑證，或以相同的金鑰類型重新簽發時，會直接覆寫原本的檔案，網站與 Stream 不需要變更。改用另一種金鑰類型簽發，或從另一個設定簽發，會產生一張新憑證與一組新檔案，網站仍會載入舊檔案。要將它們換到新憑證：

1. 在憑證列表中開啟**新**憑證的 **⋯** 選單，選擇**在站點/串流上替換**。
2. 選擇網站與 Stream。清單會顯示每個 server 區塊目前載入的憑證；用**目前使用的憑證**篩選，可以只顯示載入舊憑證的項目。
3. 檢查變更，然後點選**替換**。

只有您選取的 `ssl_certificate` 與 `ssl_certificate_key` 的值會改變，而且一定成對改變。Nginx UI 會先將每個檔案的舊版本存入歷史紀錄，再寫入所有檔案，然後只測試一次設定、重新載入一次 Nginx。任何一步失敗，所有檔案都會恢復為原本的內容。

有些列無法選取，並會說明原因：

| 情況 | 處理方式 |
| --- | --- |
| 憑證或金鑰寫在被 include 的檔案中 | 修改該檔案，其他檔案可能也在使用它。 |
| 路徑中含有變數，或不是檔案路徑 | 手動修改網站。 |
| 憑證寫在 server 區塊之外 | 手動修改，它對其他網站也有效。 |
| server 區塊中還有一張與新憑證金鑰類型相同的憑證 | 替換那一張。Nginx 對每種金鑰類型只使用一張憑證，這樣同時使用 ECDSA 與 RSA 憑證的網站仍會保留兩張。若已有兩張同類型的憑證，請先手動刪除其中一張。 |
| server 區塊中還有一張無法讀取金鑰類型的憑證，例如放在 Nginx 設定目錄之外的憑證 | 手動修改網站。 |
| 檔案無法讀取或解析 | 檢查檔案的權限與語法。 |
| 網站處於維護模式 | 先關閉維護模式。 |
| 網站由 [Ingress](./ingress.md) 產生 | 修改 Ingress。 |
| Nginx 載入的是 `sites-enabled` 或 `streams-enabled` 中的副本，而不是連結 | 將副本換成連結，或手動修改。 |

- **網域名稱**：若新憑證未涵蓋所選 server 區塊中的某個名稱，需要您確認後才會替換。正規表示式與以 `.*` 結尾的名稱無法比對，只會列出。
- **相對路徑**可以辨識，替換後會變成絕對路徑。
- **已停用的網站與 Stream** 也會修改，但 Nginx 只測試它載入的檔案。
- **檔案有變更**：若清單載入之後，所選的檔案或憑證有所變更，則不會寫入任何內容，並會重新載入清單。
- **其他節點**：修改後的檔案會連同憑證一起傳送到同步節點，與逐一儲存網站時相同。每個節點自行測試收到的檔案，失敗時會發送通知，但不會復原本節點上的變更。

舊憑證會留在清單中並繼續續期。等**被使用於**欄顯示沒有設定再載入它時，就可以刪除。

<a id="忽略建議"></a>

## 忽略建議 {#ignoring-advisories}

若某則建議不適用於您，可以將它忽略。忽略有三種範圍：

| 範圍 | 涵蓋內容 |
| --- | --- |
| 一張憑證的一則建議 | 該憑證的這則建議。 |
| 一張憑證的所有建議 | 為該憑證回報的所有內容。 |
| 所有憑證的一則建議 | 所有憑證（包含日後新增的）的這則建議。節點層級的建議 `renewal_interval_too_long` 與 `renew_after_issuance_too_short` 也以這種方式忽略。 |

忽略是永久的：它會一直保留到您手動恢復為止，憑證續期後也不會失效，只有刪除憑證時才會一併刪除。被忽略的建議不計入**需要處理**，不會觸發通知，也不影響
`audit` 的結束狀態。遷移指南會在**已忽略**下列出每則忽略，點選**恢復**即可取消。`fix` 命令對已忽略的建議仍然有效。

<a id="通知"></a>

## 通知 {#notifications}

Nginx UI 會在啟動時以及之後每六小時檢查一次建議。每張憑證的每則新建議只會依嚴重程度發送一次錯誤或警告通知，只要它持續存在就不會重複通知。建議消失後若再次出現，會重新通知。被忽略的建議永遠不會通知。

[DNS-01 驗證](#validation-unavailable)建議中「沒有已啟用的外掛提供該 DNS 供應商」這種情況，要在首次發現至少一小時後的檢查中仍然存在才會通知，因此外掛仍在安裝（例如剛升級完）或正在重新啟動時不會誤報。

<a id="命令列"></a>

## 命令列 {#command-line}

### 離線：`nginx-ui cert` {#offline-nginx-ui-cert}

這些命令直接讀取節點的資料庫，因此無論 Nginx UI 是否正在執行都能使用。請在節點上執行，並指定此安裝的設定檔：

```shell
nginx-ui --config /usr/local/etc/nginx-ui/app.ini cert audit
```

在官方 Docker 映像中，設定檔為 `/etc/nginx-ui/app.ini`：

```shell
docker exec nginx-ui nginx-ui --config /etc/nginx-ui/app.ini cert audit
```

`cert audit` 會印出一張表格，每則建議一列，接著列出每則建議的處理方式與本頁對應章節的連結（命令輸出為英文）：

```text
CERTIFICATE              RULE                       SEVERITY  STATE             FIX     SUMMARY
example.com (#1)         must_staple_unsupported    error     since 2025-05-07  auto    Let's Encrypt rejects every order that asks for OCSP Must-Staple, so this certificate cannot renew.
                         auto_renewal_disabled      warning   active            auto    Certificate lifetimes are getting shorter, so a certificate that is not renewed automatically expires sooner.
legacy.example.org (#2)  ca_discontinued            error     since 2025-10-31  guided  Buypass stopped issuing TLS certificates and its ACME directories are gone, so this certificate cannot renew.
(node)                   renewal_interval_too_long  warning   from 2027-02-10   guided  The renewal threshold is more than half of the shorter Let's Encrypt lifetime, so certificates renew before half of it has passed.
```

| 選項 | 作用 |
| --- | --- |
| `--json` | 輸出與 `GET /api/cert_advisories` 相同的結構：`rules`、`findings`、`ignores` 與 `counts`。 |
| `--rule <id>` | 只回報這則建議，可重複使用以指定多則。 |
| `--include-ignored` | 一併列出已忽略的建議。 |

`cert audit` 的結束狀態：

| 狀態 | 意義 |
| --- | --- |
| `0` | 沒有需要處理的建議，已忽略的建議不計入。 |
| `3` | 至少有一則建議需要處理。 |
| `1` | 稽核無法完成，例如規則名稱未知或資料庫無法讀取。 |

因此可以作為 cron 或 CI 中的檢查：

```shell
nginx-ui --config /usr/local/etc/nginx-ui/app.ini cert audit --rule must_staple_unsupported
if [ $? -eq 3 ]; then
  echo "a certificate can no longer renew" >&2
fi
```

::: warning 離線時不檢查 DNS 供應商
DNS 供應商由外掛提供，而外掛只有在服務執行時才會載入。因此 `cert audit` 無法判斷 DNS-01 憑證的供應商是否由某個外掛提供，它會略過
[DNS-01 驗證無法使用](#validation-unavailable)中的這部分檢查，而不是為每張這樣的憑證都回報一則建議，並在標準錯誤輸出中說明。DNS 認證缺失的情況仍會回報。需要完整檢查時，請使用
`nginx-ui ctl certificates audit`。
:::

忽略與恢復建議。`--cert` 可以是 `audit` 中列出的憑證 ID 或名稱（請如上方一樣加上 `--config`）：

```shell
# 一張憑證的一則建議
nginx-ui cert ignore --cert example.com --rule auto_renewal_disabled --reason "renewed by another tool"
# 一張憑證的所有建議
nginx-ui cert ignore --cert 7 --rule '*'
# 所有憑證的一則建議，節點層級的建議也使用這種形式
nginx-ui cert ignore --all-certs --rule renewal_interval_too_long

# 以相同的選擇條件恢復，或使用忽略紀錄的 ID
nginx-ui cert unignore --cert example.com --rule auto_renewal_disabled
nginx-ui cert unignore --id 3
```

對支援一鍵修復的兩則建議執行修復：

```shell
nginx-ui cert fix --cert example.com --rule must_staple_unsupported
nginx-ui cert fix --cert example.com --rule auto_renewal_disabled
```

修復 Must-Staple 後，命令會提醒您憑證仍需重新簽發。

### 透過 API：`nginx-ui ctl certificates` {#through-the-api-nginx-ui-ctl-certificates}

同樣的操作也可以對正在執行的實例進行，端點與權杖的設定請見[命令列介面](./cli)。`audit` 需要 `api:read` 權杖，其他命令需要 `api:write`。

```shell
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates audit --include-ignored
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates ignore --cert 7 --rule ca_discontinued --reason "moving to another CA"
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates unignore --id 3
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates fix --cert 7 --rule must_staple_unsupported
```

這些命令以 JSON 格式輸出 API 回應。`audit` 包含 DNS 供應商檢查，結束狀態與 `cert audit` 相同：至少有一則建議需要處理時為 `3`。與
`cert` 不同的是，這裡的 `--cert` 只接受憑證 ID，`audit` 也沒有表格輸出與 `--rule` 篩選，請自行篩選 JSON，例如使用 `jq`。
