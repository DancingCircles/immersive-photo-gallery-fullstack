# V2 素材接入与入库设计

## 目标

将许可合规的 Wikimedia Commons 图片或 owner 手动导入资料，自动处理成可追溯的待发布作品；重复、不合规、损坏或处理失败的素材被安全拒绝并保留紧凑审计记录。

## 范围

V2 包含来源采集、异步任务、临时下载、图片检查、SHA-256 与感知哈希去重、MinIO/S3 兼容存储、原图与 WebP 衍生图、拒绝审计，以及 owner CLI。

V2 不包含 OCR、Qwen、摄影评分、标签生成、向量检索、定时推荐、公开写接口或 AI 助手；这些功能分别属于 V3 至 V6。

## 架构

Worker 从 PostgreSQL 租约队列领取任务；一个任务仅处理一个 `source_item`。阶段为：

```text
queued -> claimed -> downloading -> inspecting -> storing -> persisted -> completed
                         |             |             |
                         +-----------> rejected <-----+
                         +-----------> retryable/failed
```

外部调用仅位于 source adapter 和 object store adapter。领域服务负责状态迁移、许可门槛、幂等和拒绝原因；仓储负责 PostgreSQL；临时文件由处理器创建，并在成功、拒绝和异常路径都清除。

## 来源和许可

首个自动来源为 Wikimedia Commons MediaWiki API。每个来源记录保存 provider、外部 ID、文件页、原始媒体 URL、作者、来源描述、许可证名称/URL/快照与抓取时间。

仅以下许可证可进入下载阶段：Public Domain、CC0、CC BY、CC BY-SA。缺少可验证署名、来源或许可证信息时直接拒绝。手动导入经 owner CLI 提供本地文件或 URL，且必须提供同样完整的来源与许可数据。

## 存储和媒体处理

`storage.ObjectStore` 是唯一的对象存储边界。V2 使用 MinIO 实现，且兼容未来 S3/R2。

```text
originals/{workID}/{sha256}.{ext}
derivatives/{workID}/thumb-480-v1.webp
derivatives/{workID}/display-1600-v1.webp
```

原图对象不可覆盖；衍生图可随处理版本重建。数据库只记录对象键、格式、尺寸、字节数、哈希和处理版本，不保存二进制。可解码且满足最小尺寸的图像才会被处理；V2 统一生成 480px 缩略图与最大 1600px 展示图的 WebP。

## 幂等、去重和失败

`source_items(provider, external_id)` 唯一，原始文件 SHA-256 唯一；任一命中都不会重复建作品。感知哈希与已有通过素材的距离不高于阈值时拒绝为近似重复。向量相似性不参与 V2 删除或拒绝。

仅连接超时、速率限制和 5xx 等临时失败可重试，最多两次；许可缺失、媒体损坏、尺寸不足、精确或近似重复均为终态拒绝。所有拒绝仅保留来源身份、原因码、时间、尝试次数和少量诊断信息，不保留下载二进制。

## 数据和运行边界

新增 `source_items`、`ingestion_jobs`、`rejection_records`，并扩展资产元数据以保存原图、衍生图、哈希和处理版本。迁移保持前向且不重写 V1 公开数据。

不增加 Redis 或消息队列。Worker 默认并发 1；任务通过租约避免重复领取。Compose 新增仅用于本地开发的 MinIO。密钥只通过环境变量提供。

## Owner CLI

不建立公开写接口。V2 CLI 提供：`source sync`、`import`、`jobs retry` 和 `rejections inspect`。命令只在 owner 受控环境使用，输出中不得打印密钥。

## 验收和测试

必须覆盖许可白名单、状态迁移、两次重试上限、来源与内容幂等、精确/近似重复、对象键、临时文件清理和拒绝二进制不保留。使用假 Wikimedia、假对象存储和录制响应做单元/管线测试；使用 MinIO 与 PostgreSQL Compose 服务做端到端测试。

验收链路是：一条合规 Wikimedia 来源记录入队，经下载、检查、去重和 MinIO 存储后成为可追溯的待发布作品，并可从数据库看到原图、缩略图和展示图元数据。
