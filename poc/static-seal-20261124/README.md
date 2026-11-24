# OpenBao 2.7 静态自动解封原型（2026-11-24，工作包 ①）

目的：在隔离一次性容器中用锁定镜像证明静态密封初始化、零人工解封重启恢复，并记录真实响应字段。**本原型不接触平台集群，密钥为一次性抛弃值。**

## 运行方式

```sh
./run-proto.sh        # 幂等；./data 已初始化时跳过 init 只做重启恢复验证
```

- 镜像：`ghcr.io/openbao/openbao@sha256:4ca9310dd2a50c746d4227f44058088ee0470a8470031ee3f09cc8b1a69dd7f6`（与集群锁定摘要一致），实报 `OpenBao v2.7.0 (ca305a02daa68b203325daa1b25c18d7a252d4b3)`。
- `secrets/`（密钥与 root token）、`data/`（raft 数据）已 gitignore，不入库。

## 真实记录的字段（脱敏）

**初始化前 `GET /v1/sys/seal-status`：**

```json
{"type":"static","initialized":false,"sealed":true,"t":0,"n":0,"progress":0,
 "recovery_seal":true,"recovery_seal_type":"shamir","storage_type":"raft"}
```

**`POST /v1/sys/init` 请求体（本原型）：** `{"recovery_shares":3,"recovery_threshold":2}`

**初始化响应结构（值脱敏，仅记录形状）：**

```json
{"keys":[], "keys_base64":[], "recovery_keys":["<3 项>"], "recovery_keys_base64":["<3 项>"], "root_token":"<存在>"}
```

关键结论：`keys`/`keys_base64` 字段**存在但为空数组**，恢复材料只出现在 `recovery_keys(_base64)`。消费方必须读取 recovery 字段；把空 `keys` 当失败或把旧 Shamir unseal shares 解析逻辑套上来都会错。这就是方案 §4.2 要求"同步调整初始化响应解析"的实证依据。

**初始化后（从未调用任何 unseal API）：**

```json
{"type":"static","initialized":true,"sealed":false,"t":2,"n":3,
 "recovery_seal":true,"recovery_seal_type":"shamir","cluster_id":"<uuid>","storage_type":"raft"}
```

`sealed=false` 由静态密钥自动解封达成；seal-status 的 `t=2,n=3` 反映的是恢复分片阈值 3 份/2。

**进程重启（同一密钥文件挂载，零人工输入）：** `sealed=false`，`cluster_name/cluster_id` 不变；重启前写入的 KV 数据原样读回（`{"probe":"before-restart"}`）。全程未调用 `/v1/sys/unseal`。

## 配置事实与实现注意（供工作包 ③）

1. `seal "static"` 参数名：`current_key_id` + `current_key`（支持 `file://`、`env://`），密钥必须恰好 32 字节；key id 与密钥内容一一对应，轮换用 `previous_key_id/previous_key` 做 n-1→n。
2. **OpenBao 2.7 核心不含 `file` 存储后端**（`unknown storage type file`），内置为 raft；与平台 Chart 现状一致，勿在安装器生成 file 配置。
3. `api_addr` 必填：缺省时 raft + static 初始化直接失败（`Error initializing core: missing API address`）。
4. `disable_mlock` 字段仅产生 WARN，可保留（集群配置同样在用）。
5. 直接传配置文件路径时镜像入口有 "ignoring duplicate configuration" 警告，无实际影响；Chart 使用 `-config=<文件>` 同款方式。
6. 密钥文件为裸 32 字节（`openssl rand -out x.key 32`），`file://` 直接读。

## 原型范围与后续

已证明：静态初始化、零解封调用、重启自动恢复、数据完整。未覆盖（属工作包 ③/⑦ 及 S 组标准）：密钥丢失/错误密钥注入（S05/S06）、实例隔离（S08）、包与日志无秘密检查（S04）、重启时依赖业务的真实恢复顺序（R01/R08，需 API/Worker 接入）。
