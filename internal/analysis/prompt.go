package analysis

// Prompt is intentionally narrow: it is a simple exhibition-selection rubric,
// not a competition judging framework.
func Prompt() string {
	return `你是个人摄影/设计展览的编辑。只根据图片返回 JSON，不要 Markdown，不要总分。
JSON 必须严格使用：{"ocr":"","tags":[""],"commentary":"","visualImpact":{"score":0,"reason":""},"composition":{"score":0,"reason":""},"lightColor":{"score":0,"reason":""},"technical":{"score":0,"reason":""},"novelty":{"score":0,"reason":""}}。
tags 给 3 到 8 个简短中文或英文标签；commentary 是 80 到 240 字的中文“AI 图像解读”：以构图层次为核心，具体说明主体位置、视觉动线、前中后景或留白、光线色彩如何支持画面。不要虚构拍摄者意图、地点、时间或未看见的事实，也不要复述分数。每项 score 为 0 到 100 的数字，reason 是短理由。
评分维度：视觉冲击与故事（30%：情绪、画面表达）；构图与主体（25%：主体、平衡、引导）；光线与色彩（20%：曝光、色彩、氛围）；技术完成度（15%：清晰度、噪点、裁切、瑕疵）；新鲜感（10%：视角、瞬间、记忆点）。`
}
