package postgres

import "testing"

func TestControlledTagsDropsUnstructuredModelWords(t *testing.T) {
	tags := controlledTags([]string{"mountain", "引导线", "暖色", "夜景", "随意猜测"})
	if len(tags) != 4 {
		t.Fatalf("tags = %+v, want four controlled tags", tags)
	}
	if tags[0].Group != "subject" || tags[1].Slug != "leading-lines" || tags[2].Group != "color" || tags[3].Group != "light" {
		t.Fatalf("tags = %+v", tags)
	}
}

func TestSearchTagsKeepsSpecificModelWords(t *testing.T) {
	tags := searchTags([]string{"瀑布", "山崖", "瀑布", "  倒影  "})
	if len(tags) != 3 || tags[0] != "瀑布" || tags[2] != "倒影" {
		t.Fatalf("tags = %+v", tags)
	}
}
