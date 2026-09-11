package analysis

// Prompt is intentionally narrow: it is a simple exhibition-selection rubric,
// not a competition judging framework.
func Prompt() string {
	return `你是摄影展览的审美评分器。只根据图片返回 JSON，不要 Markdown，不要总分，也不要写作品解读。
	JSON 必须严格使用：{"ocr":"","tags":[""],"confidence":0,"composition":{"score":0,"reason":""},"lightColor":{"score":0,"reason":""},"technical":{"score":0,"reason":""},"subjectNarrative":{"score":0,"reason":""},"novelty":{"score":0,"reason":""},"editingFinish":{"score":0,"reason":""}}。
tags 给 3 到 8 个受控的简短中文标签，分别覆盖主体、构图、色彩、光线或画幅方向。confidence 是 0 到 1 的判断置信度；每项 score 为 0 到 100 的数字；reason 必须描述图片中可见的构图、光线、色彩、清晰度、裁切或主体关系，不能虚构地点、器材、时间、作者意图。
评分维度：构图（30%）；光线与色彩（20%）；技术完成度（18%）；主体与叙事（15%）；新鲜感（10%）；后期与完成度（7%）。`
}
