# Netatmo 原生接入：维护方部署与验收清单（仅评审）
 
本说明面向 ThingsPanel 维护/部署人员。当前 CE v1.4.9 **不支持** 此候选功能。独立插件和原生授权后台已通过隔离模拟全链（含断开重连与新数据），没有厂商实物验收。不要在生产环境开启评审标记或替换现有信任根。下列步骤是发布时的检查条件，不是当前生产安装命令。

## 1. 审核版本与授权

- Backend review [PR329](https://github.com/ThingsPanel/thingspanel-backend-community/pull/329)，Frontend [PR467](https://github.com/ThingsPanel/thingspanel-frontend-community/pull/467)，Connector [PR2](https://github.com/ThingsPanel/thingspanel-connector-netatmo-weather/pull/2)。真实隔离验收使用 backend `8e332d469094c712719198c6f12be672c8b9712e`、connector `9da58b2c5300d29b49db02ebfb7e5033c7e573ae`，非正式发布版。
- 待三方代码独立评审、协调正式版本、验实物、锁定最新正式镜像，以及维护方生成正式签名目录后，再开放功能。当前不得使用本地临时签名作为生产信任。
- 使用经 Netatmo 正式批准并由部署方控制的 OAuth 应用。仅请求 `read_station`，登记实际 ThingsPanel HTTPS 域名下的 `/service-access/netatmo-return` 作为精确回调地址。厂商实际兼容性、授权范围、运行限制和发行权还需确认。

## 2. 必需的保护措施

真实候选启用点：后端 `TP_NETATMO_NATIVE_REVIEW`、前端 `VITE_NETATMO_NATIVE_CONNECT`、连接器 `NETATMO_NATIVE_BROKER_REVIEW` 默认关闭。维护方须在审批完毕后统一协调，不得只打开其中一个。

后端需要 PostgreSQL、Redis 及实际 native session 认证，既有 Casbin 权限要求同时满足：正确租户管理员的 `api/v1/service/access` 和 `api/v1/device/service/access/batch`（不能依靠未注册资源的宽松通行）。用户向导不允许输入厂商长效令牌。

保护文件仅在后端容器挂载，采用受信任目录内的绝对路径、真实普通文件而非符号链接，0400/0600 权限；禁止进入日志、截图、镜像、仓库或资源中心：
- `TP_NETATMO_POLICY_FILE`：精确映射 `origin` 与 `entries`，每条含 tenant_id、access_id、station_id、client_id、client_secret；不可由插件/浏览器自选租户、站点或 app。
- `TP_NETATMO_KEYRING_FILE`：独立密钥文件，包含 active_version 与 keys（版本→独立随机32字节密钥的标准 Base64）；不能使用示例或平台其他密钥。如果轮换，保留历史密钥直到受保护数据迁移确认。备份、恢复和密钥轮换由维护方管理。不得放在服务接入 voucher。

启动时校验配置和受控组件迁移；无授权/权限不符应拒绝，故障不应返回凭据。禁止公网暴露 `/api/v1/plugin/netatmo/` 及任何反向代理别名；前端只支持同源 HTTPS 的授权路由，不记录 code/state、禁止缓存，回调响应 no-referrer。不能使用测试 CA、模拟域名或本地签名发布。

## 3. 试点用户路径

正式部署后，由维护方按当前试点协议创建/核对租户、服务接入点和已授权的实际 NAMain，安全配置上述映射。用户登录 ThingsPanel，以自己的租户管理员身份点击「连接 Netatmo」，在 Netatmo 登录、同意读取天气数据，回到 ThingsPanel 添加站点。现阶段不是自助配置任意站点的通用服务。

- 同一站点重复添加应返回同一设备，核对六项字段和时间；不能将缺失数据补成零。
- 点击断开后平台停止采集、保留设备和历史，再次连接应写入比断开前更新的时间戳；不需要安装 Home Assistant 或手工重启插件。
- 如果更换实际站点或撤回授权，需重新走受保护的授权/绑定流程。Netatmo 全局授权撤销由用户在厂商设置管理。

## 4. 现场验收（尚未完成）

1. 使用已授权真实厂商账户和 NAMain，验证 OAuth authorize→callback→首次采集，API 合约、站点归属、数据值及单位与官方 App 对照。
2. 观察自然 15 分钟采集周期、令牌正常过期/刷新、网络暂断后的新时间戳，拒绝外国租户/错误站点/无授权请求。
3. 断开/重连对实际设备ID、历史数据、物模型保留做回读，确认不会显示伪造在线或重复设备。
4. 正式签名镜像清单核对两架构，实际稳定安装及维护权限；禁止对照实验签名发布。
5. 独立维护方审核后再按资源中心规范发布插件及原生物模型导出的设备模板，回读真实审批状态。

现有测试可复核：[原生实际隔离](https://github.com/ThingsPanel/thingspanel-connector-netatmo-weather/actions/runs/52566192014)、[无需重启且新数据实际入库](https://github.com/ThingsPanel/thingspanel-connector-netatmo-weather/actions/runs/52570191761)、[模型字段代码/双架构检查](https://github.com/ThingsPanel/thingspanel-connector-netatmo-weather/actions/runs/52577449731)。只使用合成 HTTPS 厂商；真实厂商验证不能被这些结果替代。

### Resource Center card asset

`assets/netatmo-weather-cover.png` is an original 300 × 140 illustration in the existing ThingsPanel connector-card style. It depicts generic indoor measurements, not a photograph or the manufacturer's product design. Review it alongside the prepared content; it is not an uploaded cover and must not be represented as an approved market asset.

### Native template portability evidence
Actual product export and independent tenant install passed [52588184436](https://github.com/ThingsPanel/thingspanel-connector-netatmo-weather/actions/runs/52588184436); see [unaltered isolated export and import readback](native-template-evidence/README.md). The owner must still authorize a real device; importing a portable template confers no provider authorization. Production signing and real provider acceptance are separate.
