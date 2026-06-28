package imp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func TestSplitText_Chinese(t *testing.T) {
	src := `Chuong 1 Gap dau
Truong Tam buoc vao khach san, goi mot binh ruou.

Li Tu ngong dau tu goc.

Chuong 2 Chia ly
Troi sang Truong Tam day chia tay.

Chuong 3：Quyet chien
Dem tuy, hai nguoi doi mat.`

	got := splitText(src, defaultChapterRegex)
	if len(got) != 3 {
		t.Fatalf("want 3 chapters, got %d", len(got))
	}
	want := []struct{ title, headOf string }{
		{"Gap dau", "Truong Tam buoc vao khach san"},
		{"Chia ly", "Troi sang Truong Tam day chia tay"},
		{"Quyet chien", "Dem tuy"},
	}
	for i, w := range want {
		if got[i].Title != w.title {
			t.Errorf("ch%d title: got %q want %q", i+1, got[i].Title, w.title)
		}
		if !strings.HasPrefix(got[i].Content, w.headOf) {
			t.Errorf("ch%d content head: got %q want prefix %q", i+1, got[i].Content, w.headOf)
		}
	}
}

func TestSplitText_ChineseWithMarkdownPrefix(t *testing.T) {
	src := `# Chuong 1 Ha tham
Noi dung mot.

## Hoi thu hai Song gio
Noi dung hai.`

	got := splitText(src, defaultChapterRegex)
	if len(got) != 2 {
		t.Fatalf("want 2 chapters, got %d", len(got))
	}
	if got[0].Title != "Ha tham" || got[1].Title != "Song gio" {
		t.Errorf("titles wrong: %+v", got)
	}
}

func TestSplitText_English(t *testing.T) {
	src := `Chapter 1: The Beginning
	Hero awoke at dawn.

	Chapter II. Crossing
	The river ran cold.

	CHAPTER 3 Final
	A blade fell.`

	got := splitText(src, defaultChapterRegex)
	if len(got) != 3 {
		t.Fatalf("want 3 chapters, got %d", len(got))
	}
	if got[0].Title != "The Beginning" {
		t.Errorf("ch1 title: %q", got[0].Title)
	}
	if got[1].Title != "Crossing" {
		t.Errorf("ch2 title: %q", got[1].Title)
	}
	if got[2].Title != "Final" {
		t.Errorf("ch3 title: %q", got[2].Title)
	}
}

func TestSplitText_Volume(t *testing.T) {
	src := `Tap 1 Gio noi day
Noi dung tap mot.

Tap 2 May dun
Noi dung tap hai.`

	got := splitText(src, defaultChapterRegex)
	if len(got) != 2 {
		t.Fatalf("want 2, got %d", len(got))
	}
	if got[0].Title != "Gio noi day" || got[1].Title != "May dun" {
		t.Errorf("volume titles wrong: %+v", got)
	}
}

func TestSplitText_SpecialUnits(t *testing.T) {
	src := `Mo dau
Truyen thuyet co xua.

Chuong 1 Khoi hanh
Bat dau hanh trinh.

Ket thuc：Ve que
Nhieu nam sau.

Phu lich
Noi dung phu.`

	got := splitText(src, defaultChapterRegex)
	if len(got) != 4 {
		t.Fatalf("want 4, got %d", len(got))
	}
	wantTitles := []string{"Mo dau", "Khoi hanh", "Ve que", "Phu lich"}
	for i, w := range wantTitles {
		if got[i].Title != w {
			t.Errorf("unit %d title: got %q want %q", i+1, got[i].Title, w)
		}
	}
}

func TestSplitText_EnglishPrologueEpilogue(t *testing.T) {
	src := `Prologue
	Before it all began.

	Chapter 1 The Start
	Here we go.

	Epilogue: After
	Years later.`

	got := splitText(src, defaultChapterRegex)
	if len(got) != 3 {
		t.Fatalf("want 3, got %d", len(got))
	}
	if got[2].Title != "After" {
		t.Errorf("epilogue title: %q", got[2].Title)
	}
}

func TestSplitText_NoTitle_FallsBack(t *testing.T) {
	src := `Chuong 1
Tieu de khong co khoang trang, noi dung lien theo.

Chuong 2
Doan noi dung thu hai.`

	got := splitText(src, defaultChapterRegex)
	if len(got) != 2 {
		t.Fatalf("want 2, got %d", len(got))
	}
	if got[0].Title != "Chuong 1" || got[1].Title != "Chuong 2" {
		t.Errorf("fallback titles wrong: %+v", got)
	}
}

func TestSplitText_NoMatches(t *testing.T) {
	src := `Day la doan van ban khong co bat ky tieu de chuong nao.
Tat ca xu ly nhu mot doan.`
	got := splitText(src, defaultChapterRegex)
	if len(got) != 0 {
		t.Errorf("want empty, got %d", len(got))
	}
}

func TestSplitText_EmptyChapterSkipped(t *testing.T) {
	src := `Chuong 1 Tieu de
Noi dung.

Chuong 2 Chuong trong

Chuong 3 Chuong cuoi
Noi dung chuong cuoi.`

	got := splitText(src, defaultChapterRegex)
	if len(got) != 2 {
		t.Fatalf("want 2 (skip empty), got %d", len(got))
	}
	if got[0].Title != "Tieu de" || got[1].Title != "Chuong cuoi" {
		t.Errorf("titles after skip: %+v", got)
	}
}

func TestSplitText_TrailingLicenseStripped(t *testing.T) {
	src := `Chapter 1 Start
	First chapter body.

	Project Gutenberg eBook
	LICENSE TEXT HERE
	END OF EBOOK`

	got := splitText(src, defaultChapterRegex)
	if len(got) != 1 {
		t.Fatalf("want 1, got %d", len(got))
	}
	if strings.Contains(got[0].Content, "Project Gutenberg") {
		t.Errorf("trailer not stripped: %q", got[0].Content)
	}
	if !strings.HasPrefix(got[0].Content, "First chapter body.") {
		t.Errorf("body head wrong: %q", got[0].Content)
	}
}

func TestSplitText_FullWidthSpace(t *testing.T) {
	src := "Chuong 1　Gio noi day\nBac phong cu dat.\n\nChuong 2　\nVan dong.\n"
	got := splitText(src, defaultChapterRegex)
	if len(got) != 2 {
		t.Fatalf("want 2, got %d", len(got))
	}
	if got[0].Title != "Gio noi day" {
		t.Errorf("ch1 title: %q", got[0].Title)
	}
	if got[1].Title != "Chuong 2" { // chi co khoang trang day du rong -> hoi tieu de mac dinh
		t.Errorf("ch2 title: %q", got[1].Title)
	}
}

func TestSplitText_BodyPrefix(t *testing.T) {
	src := "Noi dung Chuong 1 Gio noi day\nBac phong.\n\nNoi dung　Chuong 2　May dun\nO may.\n"
	got := splitText(src, defaultChapterRegex)
	if len(got) != 2 {
		t.Fatalf("want 2, got %d", len(got))
	}
	if got[0].Title != "Gio noi day" || got[1].Title != "May dun" {
		t.Errorf("titles: %+v", got)
	}
}

func TestSplitFile_ReadsAndSplits(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "novel.txt")
	src := "Chuong 1 Khoi\nNoi dung A\n\nChuong 2 Chung\nNoi dung B\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := SplitFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("want 2, got %d", len(got))
	}
}

func TestSplitFile_EmptyError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "empty.txt")
	if err := os.WriteFile(path, []byte("   \n  \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := SplitFile(path)
	if err == nil {
		t.Fatal("want error for empty file")
	}
}

func TestSplitFile_GBKEncoded(t *testing.T) {
	src := "Chuong 1 Khoi\nNoi dung A\n\nChuong 2 Chung\nNoi dung B\n"
	data, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "gbk.txt")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := SplitFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("want 2, got %d", len(got))
	}
	if got[0].Title != "Khoi" || got[1].Title != "Chung" {
		t.Errorf("titles: %+v", got)
	}
}

func TestSplitFile_UTF8BOM(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bom.txt")
	src := "﻿Chuong 1 Khoi\nNoi dung A\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := SplitFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Title != "Khoi" {
		t.Fatalf("BOM file: %+v", got)
	}
}

func TestSplitText_SectionAndAct(t *testing.T) {
	src := `Muc 1 Bat dau
Noi dung mot.

Man thu hai Cao diem
Noi dung hai.`
	got := splitText(src, defaultChapterRegex)
	if len(got) != 2 {
		t.Fatalf("want 2, got %d", len(got))
	}
	if got[0].Title != "Bat dau" || got[1].Title != "Cao diem" {
		t.Errorf("titles: %+v", got)
	}
}

func TestSplitText_UppercaseNumbers(t *testing.T) {
	src := `Chuong Mot Khoi
Noi dung mot.

Chuong Hai muoi Chung
Noi dung hai.`
	got := splitText(src, defaultChapterRegex)
	if len(got) != 2 {
		t.Fatalf("want 2, got %d", len(got))
	}
	if got[0].Title != "Khoi" || got[1].Title != "Chung" {
		t.Errorf("titles: %+v", got)
	}
}

func TestSplitText_BracketWrapped(t *testing.T) {
	src := `【Chuong 1 Gio noi day】
Noi dung mot.

〖Chuong 2 May dun〗
Noi dung hai.

【Mo dau】
Noi dung moi.`
	got := splitText(src, defaultChapterRegex)
	if len(got) != 3 {
		t.Fatalf("want 3, got %d", len(got))
	}
	if got[0].Title != "Gio noi day" || got[1].Title != "May dun" {
		t.Errorf("titles: %+v", got)
	}
	if got[2].Title != "Mo dau" {
		t.Errorf("bracket spkw title: %q", got[2].Title)
	}
}
