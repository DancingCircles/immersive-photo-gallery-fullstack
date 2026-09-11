# 收尾计划：自动入库、评分与每日推荐

## 要跑通的流程

```text
Wikimedia 找图 → 入库并保存图片 → 模型分析 → 保存评分/标签/点评/OCR
                                             ↓
                              每天选出 12 张 → 前端展示当天推荐
```

不做本地手动导入、人工分析按钮、复杂队列、自动发布、向量搜索或聊天助手。

## 项目专用摄影评分 Skill v1

模型对每张入库图片一次性返回 OCR、3–8 个标签、80 字以内点评和总分 0–100。

总分由下面 5 项组成：

| 项目 | 权重 | 看什么 |
| --- | ---: | --- |
| 视觉冲击与故事 | 30 | 是否吸引人、是否有情绪或画面表达。 |
| 构图与主体 | 25 | 主体是否清楚、画面是否平衡、视线是否被引导。 |
| 光线与色彩 | 20 | 光线、曝光、色彩是否服务画面氛围。 |
| 技术完成度 | 15 | 清晰度、噪点、裁切和明显瑕疵。 |
| 新鲜感 | 10 | 视角、瞬间或表达是否有记忆点。 |

这是为展览挑图用的简单标准，不是摄影比赛裁判系统。模型必须给每项简短理由；总分由后端按权重计算，不直接相信模型给的总分。

参考：PPA 的技术、构图、光线、色彩、故事与冲击维度；IPA 的原创性、创意、执行与整体影响；RPS 对技术、构图和艺术表达的区分。

## 每日 12 张推荐

- 只从已有分析结果的作品中挑选。
- 优先高分；同分时优先较久未被推荐的作品。
- 每天写入一份当天的 12 张推荐，前端直接读取。
- 图片不足 12 张时，返回现有数量，不凑数。

## 三天安排

### 第 1 天：评分 Skill

- 把这套 5 项评分写成 DeepSeek Vision 提示词与固定 JSON 结果。
- 接通一次图片分析，保存 OCR、标签、点评和评分。
- 用 fake DeepSeek Vision 测试评分结果与数据保存。

### 第 2 天：入库自动分析

- 图片入库成功后自动触发分析。
- 模型不可用时保留图片，记录失败原因；下次可继续处理。
- 用一张 Wikimedia 图片跑完整流程。

### 第 3 天：每日推荐

- 每天生成 12 张高分且尽量不重复的推荐。
- 接通已有推荐读取接口。
- 跑完整测试、Compose 和一次手动演示。

## 参考资料

- [PPA：12 Elements of a Merit Image](https://www.ppa.com/ppmag/articles/12-elements-of-a-merit-image)
- [International Photography Awards：Judging Process](https://www.photoawards.com/rules/)
- [Royal Photographic Society：照片评价的 skill、craft、artistry](https://rps.org/news/groups/landscape/news/newsletter-articles/2024-articles/july-2024/a-series-of-checkpoints-to-appraise-photographs/)
