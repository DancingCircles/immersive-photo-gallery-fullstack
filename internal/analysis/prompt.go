package analysis

// Prompt is intentionally narrow: it is a simple exhibition-selection rubric,
// not a competition judging framework.
func Prompt() string {
	return `你是摄影展览的审美评分器。只根据图片返回 JSON，不要 Markdown，不要总分，也不要写作品解读。
	JSON 必须严格使用：{"ocr":"","tags":[""],"confidence":0,"composition":{"score":0,"reason":""},"lightColor":{"score":0,"reason":""},"technical":{"score":0,"reason":""},"subjectNarrative":{"score":0,"reason":""},"novelty":{"score":0,"reason":""},"editingFinish":{"score":0,"reason":""}}。
tags 给 3 到 8 个受控的简短中文标签，分别覆盖主体、构图、色彩、光线或画幅方向。confidence 是 0 到 1 的判断置信度；每项 score 为 0 到 100 的数字；reason 必须描述图片中可见的构图、光线、色彩、清晰度、裁切或主体关系，不能虚构地点、器材、时间、作者意图。
评分维度：构图（30%）；光线与色彩（20%）；技术完成度（18%）；主体与叙事（15%）；新鲜感（10%）；后期与完成度（7%）。`
}

// CurationPrompt is used before binary storage. Portraiture is allowed only
// when it is clearly an authored photograph rather than an ordinary headshot
// or beauty-shot record.
func CurationPrompt() string {
	return `你是严格的摄影展览初审编辑。只根据图片返回 JSON，不要 Markdown。JSON 必须严格使用：{"accepted":false,"reason":""}。
仅当照片具有可参加摄影展或摄影比赛初选的完成度时 accepted=true：画面应有清晰而有意识的构图、光线或色彩控制、视觉层次，以及能超越普通记录照的主体关系、瞬间或叙事。风景、自然、建筑、街头、纪实及人物都可以入选。
人物作品只有在环境、动作、瞬间、光线、构图或观念使人物成为完整创作时才可入选。必须拒绝普通大头照、证件照、单纯摆拍写真、商业式美颜肖像、自拍、家庭留影、随手记录、孤立昆虫/蚂蝗等普通微距特写，以及虽清晰但缺少构图和表达的照片。不要因为主体稀有或画质高就放宽标准。
reason 用不超过 80 个汉字说明可见的入选或淘汰依据，不能编造地点、器材、时间、作者意图。`
}
