package domain

// CastEntry 是配角名册trong一条配角ghi chép.
//
// với Character(characters.json，Architect duy trìlõi档案)tách:
// - CastEntry 由 commit_chapter công cụtự động累加，ghi chép"出现过有名字thứ yếunhân vật"
// - Character 由 Architect rõthiết kế，ghi chép主角和th then chốt配角人格chuỗi线/特质/tier
//
// 同名时以 Character 为准(lõinhân vậtkhông进 cast_ledger)，避免lặp lại.
type CastEntry struct {
	Name string `json:"name"`
	// Aliases hiện tại没有ghi通道;预留给sẽ来"用户 steer hợp nhấttên khác"công cụ
	// (如把'李掌柜'với'老李'khai báo为同一人).MergeAppearances đãủng hộtên khác查找.
	Aliases []string `json:"aliases,omitempty"`
	BriefRole string `json:"brief_role,omitempty"` // 一句话定位(首次xuất hiện由 Writer 填，可tiếp theobổ sung;khôngđược覆盖)
	FirstSeenChapter int `json:"first_seen_chapter"`
	LastSeenChapter int `json:"last_seen_chapter"`
	// AppearanceCount 派生自 len(AppearanceChapters)，merge 时保持đồng bộ.
	// 保留rõtrường方便 UI/JSON trực tiếp读，không có需每次重算.
	AppearanceCount int `json:"appearance_count"`
	AppearanceChapters []int `json:"appearance_chapters"`
	// Promoted đánh dấu此条目đã升格到 characters.json.RecentActive 会bỏ qua这些条目，
	// 避免vớilõi档案lặp lại召回.hiện tại升格通道chưatriển khai，trường为预留 hook.
	Promoted bool `json:"promoted,omitempty"`
}

// CastIntro 是 Writer 在 commit_chapter 时对新xuất hiệnnhân vật简介khai báo.
// 仅在该名字首次出现或 ledger trong BriefRole 仍为空时才được采用.
type CastIntro struct {
	Name string `json:"name"`
	BriefRole string `json:"brief_role"`
}
