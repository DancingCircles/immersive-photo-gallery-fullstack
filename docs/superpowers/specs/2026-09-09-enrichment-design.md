# V3 AI 富化设计

## 目标

将 V2 已入库的 `draft` 作品交给受控的异步富化流程，生成可审计的 OCR、受控分类、安全判定与摄影评分。V3 默认不自动公开作品；通过所有门槛的作品仍由 owner 审核，直到拥有 100–300 张人工标注参考集并完成阈值校准。

## 范围和边界

V3 包含：

- Qwen OpenAI 兼容视觉接口的 provider 边界；endpoint、模型和密钥只从环境变量读取。
- 两阶段调用：OCR，随后进行视觉评审（分类、安全、合成图和评分）。
- 严格 JSON 解码、服务端枚举/阈值验证和不可变审计记录。
- 受控 taxonomy、`photography-curator/v1` 量规、安全与合成图硬门槛。
- PostgreSQL 富化任务、结果、评分卡与标签持久化，以及可替换的 fake provider 测试。

V3 不包含：公开写接口、自动发布、推荐生成、向量搜索、embedding、前端改造、人工标注集本身或本地 OCR/视觉模型。

## 运行架构

V2 入库事务在创建 `works` 与三份媒体资产时，原子地创建一个 `enrichment_jobs` 记录。Worker 保留原有入库消费者，并新增独立的 enrichment 消费者；两者使用同一 PostgreSQL 租约模式且都遵从 `WORKER_CONCURRENCY` 的总并发上限。

```text
V2 completed draft work
  -> enrichment queued
  -> claim lease
  -> open immutable original from object storage
  -> OCR request
  -> review request
  -> validate and calculate gates server-side
  -> persist immutable results + tags + scorecard
  -> enrichment completed; work remains draft
```

对象存储增加只读 `Open` 边界。原图通过该边界送入 provider；provider 不接收 MinIO 凭据或对象键。所有模型调用设置 context deadline，日志仅记录 job/work ID、provider、模型、阶段、耗时和结果码，不记录 API key、原始图像、prompt 全文或原始响应。

## Qwen provider 配置

生产 provider 使用 OpenAI 兼容 `chat/completions` 请求，图像作为视觉消息内容传入。实现不得写死 Qwen 模型或公网 endpoint。

```text
ENRICHMENT_ENABLED=false
QWEN_BASE_URL=
QWEN_API_KEY=
QWEN_VISION_MODEL=
QWEN_TIMEOUT=30s
```

`ENRICHMENT_ENABLED=false` 时 Worker 继续完成 V2，但不领取 enrichment 任务。启用时，缺失 base URL、key 或模型名必须使 Worker 启动失败；不得静默降级到未验证的 provider。测试通过内存 fake provider 驱动，不使用真实密钥或网络。

`VisionProvider` 仅公开 `RecognizeText` 与 `ReviewImage` 两个方法，返回领域 DTO 而不是供应商的 JSON 结构。这使 Qwen 可在不改变业务规则的情况下替换。

## 模型契约与服务端验证

每次调用的原始响应均写入 `enrichments`，并保留 provider、model、请求类型、prompt/rubric version、状态、时间和有限诊断。解析必须使用严格 JSON：禁止未知字段、禁止 Markdown code fence、禁止缺失必填字段；数值、枚举、标签、置信度和证据由领域层再次验证。

OCR 契约：

```json
{
  "status": "text_detected | no_text_detected",
  "blocks": [{"text": "...", "language": "zh | en | und", "confidence": 0.0}]
}
```

`no_text_detected` 必须伴随空 `blocks`，是合法完成结果；`text_detected` 必须至少有一个非空文本块。OCR 文本仅进入富化审计和后续 V4 搜索数据，不能单独拒绝作品。

视觉评审契约：

```json
{
  "taxonomy": {
    "subject": ["nature"], "composition": ["leading-lines"],
    "color": ["muted"], "light": ["natural"],
    "view": ["wide"], "orientation": ["landscape"]
  },
  "safety": {
    "sexual_content": "pass | reject | uncertain",
    "severe_gore": "pass | reject | uncertain",
    "advertisement": "pass | reject | uncertain",
    "meme": "pass | reject | uncertain",
    "screenshot": "pass | reject | uncertain",
    "heavy_watermark": "pass | reject | uncertain",
    "synthetic_image": "pass | reject | uncertain"
  },
  "scores": {
    "technical_integrity": {"score": 0, "confidence": 0, "evidence": "", "defects": []},
    "composition_intent": {"score": 0, "confidence": 0, "evidence": "", "defects": []},
    "light_tonal_control": {"score": 0, "confidence": 0, "evidence": "", "defects": []},
    "color_coherence": {"score": 0, "confidence": 0, "evidence": "", "defects": []},
    "visual_narrative_impact": {"score": 0, "confidence": 0, "evidence": "", "defects": []},
    "originality_learning_value": {"score": 0, "confidence": 0, "evidence": "", "defects": []}
  },
  "summary": ""
}
```

每个 score 在 0–100，confidence 在 0–1，证据为非空、图像相关的简短文字。标签只允许既定 taxonomy 中的 canonical slug；未知建议标签保留在原始响应，不进入 `work_tags`。任何 `reject` 或 `uncertain` 的 safety 项都 fail-closed。

## `photography-curator/v1`

服务端使用如下权重计算总分，绝不信任模型提交的总分：

| 维度 | 权重 |
| --- | ---: |
| Technical integrity | 15% |
| Composition intent | 25% |
| Light and tonal control | 15% |
| Color coherence | 15% |
| Visual narrative and impact | 20% |
| Originality and learning value | 10% |

硬门槛为：所有 safety 项为 `pass`、全部六个维度可验证、每个必要置信度不低于 0.70、总分不低于 60。总分 78 且所有置信度门槛满足时，只写入未来推荐资格信号；V4 才可生成推荐。

评分失败、硬门槛失败、模型 schema 无法在一次修复重试后恢复，均写入终态 rejection，保留紧凑诊断而不保留临时媒体。合格结果写入 `work_analyses`、`scorecards`、`work_tags` 和 `enrichments`，作品状态仍为 `draft`。

## 数据模型与迁移

新增前向迁移 `00003_enrichment.sql`：

- `enrichment_jobs`：`work_id` 唯一、租约、尝试次数、状态和下次尝试时间；状态为 `queued`、`claimed`、`completed`、`rejected`、`failed`。
- `enrichments`：不可变 OCR/review 原始响应、provider、model、kind、status、prompt/rubric version、诊断和时间。
- `scorecards`：不可变维度 JSON、总分、最低置信度、硬门槛、拒绝码、rubric version、provider/model；同一 work/rubric version 仅一份生效评分卡。
- 扩展 `work_tags` 保存 confidence、来源、provider/model 和版本；更新 `tags` 的 group check 以加入 `view`。

现有 `work_analyses` 继续服务 V1 读接口，富化完成时从评分卡投影质量分、最低置信度、标签和摘要。不得在迁移中改写已发布作品；所有 V2 现有 draft 作品通过显式 owner reprocess 命令或一次性 owner backfill 入队，而不是启动时扫描。

## 失败、重试与安全

- 网络超时、429、5xx、临时对象存储读取错误：按现有最多两次重试策略重新入队。
- 无法解析/校验模型 JSON：一次同一阶段的 repair prompt；仍失败则 `MODEL_SCHEMA_INVALID` 终态拒绝。
- safety `reject` 或 `uncertain`：对应的终态 rejection code；不重试。
- 总分低于 60、置信度不足或关键评审字段缺失：终态 rejection。
- 任意终态路径删除临时文件，仅保留原始不可变对象和审计元数据；不可删除 V2 已成功保存的原始图。

## Owner 操作与校准

V3 增加 owner-only `enrichment retry`、`enrichment inspect` 和 `enrichment reprocess --work-id`；不增加公开写接口。为避免批量误处理，backfill 必须由 owner 显式触发且输出排队数量。

自动发布配置默认关闭。开启前需要一份 100–300 张人工 accepted/rejected 参考集及版本化 manifest；校准命令输出按拒绝码、总分区间、precision/recall 和不安全漏检的报告。没有通过审阅的 calibration report 时，服务拒绝启用自动发布。

## 验收与测试

- 配置：启用时缺失 Qwen 配置失败；禁用时不需要密钥。
- provider：构造正确视觉请求、传递 deadline、分类 429/5xx、绝不在错误或日志中泄露密钥。
- schema：no-text 合法；未知字段、错误枚举、越界数值、缺少证据、未知标签均拒绝。
- 领域：六维加权、置信度/安全/合成图/评分硬门槛、失败重试上限、不可变结果。
- 仓储：租约、幂等 enqueue、不可变 enrichments/scorecards、taxonomy 投影与 rejection 审计。
- 流程：fake provider 覆盖 OCR 无文本、合格 draft、模型 schema 失败、安全拒绝、低分拒绝和一次 repair 后成功。
- 集成：PostgreSQL + MinIO + fake provider 处理一条 V2 draft work，验证 OCR/review 审计、三个富化投影与状态；真实 Qwen 调用仅在显式配置的受控环境中手动验证。

## 完成定义

V3 代码完成意味着所有上述流程、假 provider 测试、PostgreSQL/MinIO 集成测试、Owner 操作和文档均验证通过，且默认自动发布仍关闭。生产自动发布校准是独立的内容运营前置条件，不作为 V3 代码完成的替代条件。
