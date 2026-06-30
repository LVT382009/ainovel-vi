package rules

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// LoadOptions 是 Load nhậptham số.
//
// tệpkhông存在không算lỗi，loader 静默bỏ qua;phân tíchthất bạikhông阻断，conflicts 由 parser ghi Parsed.Conflicts.
type LoadOptions struct {
	// RulesFS 是 assets/rules 子树.thỏa thuận根thư mụctrực tiếpchứa default.md.
	// 通常đi qua fs.Sub(embedFS, "rules") 得到;nil 表示bỏ qua内置quy tắc.
	RulesFS fs.FS

	// HomeRulesDir 是 ~/.ainovel/rules/ thư mục;loader quét其下所有顶层 .md(tệp名字典序hợp nhất).空表示bỏ qua.
	HomeRulesDir string

	// ProjectRulesDir 是 ./.ainovel/rules/ thư mục(phản chiếutoàn cục，同样quét其下所有顶层 .md).空表示bỏ qua.
	ProjectRulesDir string
}

// Load 按 Default → Global → Project thứ tựđọc，trả về升序排好 Parsed 列表.
//
// merger nhậntrả về值sau只需按列表thứ tựhợp nhất即可，sau者覆盖trước者.
// không引入二phễutải — — Genre / Learned 等mở rộng层在真有内容trướckhông开洞.
func Load(opts LoadOptions) []Parsed {
	var layers []Parsed
	if p, ok := readFromFS(opts.RulesFS, "default.md", SourceDefault, "assets/rules/default.md"); ok {
		layers = append(layers, p)
	}
	layers = append(layers, readDirFromDisk(opts.HomeRulesDir, SourceGlobal)...)
	layers = append(layers, readDirFromDisk(opts.ProjectRulesDir, SourceProject)...)
	return layers
}

// readFromFS từ fs.FS đọc并phân tích;tệpkhông存在trả về (Parsed{}, false).
// displayPath 用于 Parsed.Source(便于在 sources/conflicts 里hiển为 "assets/rules/...").
func readFromFS(fsys fs.FS, name string, kind SourceKind, displayPath string) (Parsed, bool) {
	if fsys == nil {
		return Parsed{}, false
	}
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		// tệpkhông存在静默bỏ qua;其他lỗi也không阻断(loader thiết kế上không报错)
		if errors.Is(err, fs.ErrNotExist) || os.IsNotExist(err) {
			return Parsed{}, false
		}
		// 极少数 IO lỗi:作为 parse_error 暴露，避免静默
		return Parsed{
			Source: displayPath,
			Kind: kind,
			Conflicts: []Conflict{{
				Source: displayPath,
				Kind: ConflictParseError,
				Detail: "đọcthất bại: " + err.Error(),
			}},
		}, true
	}
	return Parse(displayPath, kind, data), true
}

// readFromDisk từ绝对đường dẫnđọc并phân tích;空đường dẫn或tệpkhông存在trả về (Parsed{}, false).
func readFromDisk(absPath string, kind SourceKind) (Parsed, bool) {
	if strings.TrimSpace(absPath) == "" {
		return Parsed{}, false
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		if os.IsNotExist(err) {
			return Parsed{}, false
		}
		return Parsed{
			Source: absPath,
			Kind: kind,
			Conflicts: []Conflict{{
				Source: absPath,
				Kind: ConflictParseError,
				Detail: "đọcthất bại: " + err.Error(),
			}},
		}, true
	}
	return Parse(absPath, kind, data), true
}

// readDirFromDisk quétthư mục下所有顶层 .md tệp(tệp名字典序)，逐个phân tích为 Parsed.
// 字典序bảo đảm同层多tệphợp nhấtthứ tựổn định,可预期(sau者覆盖trước者).
// bỏ qua子thư mụcvới . 开头ẩn/biên tập器tạm thờitệp(如 macOS ._x.md,emacs .#x.md)，
// 避免把脏tệp二进制内容当成sở thíchnội dung chính注入 LLM.
// 空đường dẫn或thư mụckhông存在trả về nil(静默bỏ qua，với单tệpmấtnhất quán);
// thư mục存在但读thất bại(quyền / đường dẫn其实是tệp)暴露 ConflictParseError，không静默吞错 — — 
// với readFromFS / readFromDisk 容错khế ước保持nhất quán.
// khôngđệ quy子thư mục — — 保持扁平，避免引入ẩn层级.
func readDirFromDisk(dir string, kind SourceKind) []Parsed {
	if strings.TrimSpace(dir) == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return []Parsed{{
			Source: dir,
			Kind: kind,
			Conflicts: []Conflict{{
				Source: dir,
				Kind: ConflictParseError,
				Detail: "quy tắcthư mụcđọcthất bại: " + err.Error(),
			}},
		}}
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") || !strings.EqualFold(filepath.Ext(e.Name()), ".md") {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)
	var out []Parsed
	for _, name := range names {
		if p, ok := readFromDisk(filepath.Join(dir, name), kind); ok {
			out = append(out, p)
		}
	}
	return out
}

// ainovelDirName 是 ainovel 在 user / project 两级共用 dotdir 名.
// toàn cục ~/.ainovel/rules/ vớidự án ./.ainovel/rules/ 由此对称.
const ainovelDirName = ".ainovel"

// DefaultProjectRulesDir 拼出 ./.ainovel/rules/ 绝对đường dẫn(基于给定dự ánthư mục).
// 调用方传入dự án根，避免在 loader nội bộphụ thuộc cwd;phản chiếu DefaultHomeRulesDir.
func DefaultProjectRulesDir(projectDir string) string {
	if projectDir == "" {
		return ""
	}
	return filepath.Join(projectDir, ainovelDirName, "rules")
}

// DefaultHomeRulesDir 拼出 ~/.ainovel/rules/ thư mục绝对đường dẫn.
// home phân tíchthất bạitrả về空串(调用方据此bỏ qua该来源).
func DefaultHomeRulesDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ainovelDirName, "rules")
}

// homeRulesReadme 是首次引导时ghi ~/.ainovel/rules/README.txt giải thích.
// 刻意用 .txt sau缀而非 .md — — loader 只quét .md，这份giải thíchkhông会được当成quy tắc注入 LLM.
const homeRulesReadme = `这里放toàn cục写作sở thích，跨所有书生效.

最đơn giản:新建一个 .md tệp(如 my-style.md)，用大白话写sở thích就行 — — 
不cần任何định dạng,不cần YAML:

 # vai
 - 主角林尘别写成圣母，外冷内热即可
 # 风格
 - 多用身体感知(指节发白)替代情绪nhãn(紧张)
 - hội thoại别太书面

这些会原样交给 editor 按语义xem xét.多个 .md 按tệp名字典序hợp nhất;
点开头的ẩntệp,非 .md tệp都会被phớt lờ(所以这份 README.txt 不会被当成quy tắc).

进阶(tùy chọn):想要"字数 / 禁词"这类硬性,确定的机械kiểm tra，
可在tệp顶部加一đoạn YAML front matter — — commit_chapter 会逐字số,cưỡng bức报错:

 ---
 chapter_words: 3000-6000 # chương字数phạm vi
 forbidden_phrases: ["某种程度上"] # 禁用短语，出现即报错
 fatigue_words: {不禁: 1} # 疲劳词，每章超ngưỡngcảnh báo
 ---
 (下面照常写大白话sở thích)

不写也没quan hệ:常见 AI 套句,疲劳词的机械基线已内置，开箱即用.

tảiưu tiên(高 → 低):./.ainovel/rules/*.md(本书) > ~/.ainovel/rules/*.md(这里) > 内置mặc định
`

// EnsureHomeRulesDir 尽力tạo ~/.ainovel/rules/ thư mục并ghi README.txt 引导，
// 让用户khám phá这个toàn cụcsở thíchmở rộng点,知道怎么写.
// nice-to-have，非th then chốtđường dẫn:home phân tíchthất bại或ghi出错都静默吞掉，绝không阻断khởi động.
func EnsureHomeRulesDir() {
	if dir := DefaultHomeRulesDir(); dir != "" {
		_ = ensureRulesDirAt(dir)
	}
}

// ensureRulesDirAt tạothư mục并把 README.txt 写成hiện tại引导bản mẫu，是 EnsureHomeRulesDir 可测内核.
// README.txt 是系统tạo引导tệp(用户sở thích写在 *.md，它khôngđược loader tải)，每次都覆盖为
// mới nhấtbản mẫu — — không保留旧内容，也就khôngcần任何phiên bảntương thíchlogic.
func ensureRulesDirAt(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "README.txt"), []byte(homeRulesReadme), 0o644)
}

// DefaultOptions 根据hiện tại工作thư mục构造常用 LoadOptions.
//
// 适合 Host khởi động时调用一次，让 ContextTool / CommitChapterTool 复用同一份cấu hình.
// phân tích cwd thất bại时 ProjectRulesDir 留空(loader 会bỏ qua该来源).
//
// đường dẫn语义:ProjectRulesDir ràng buộc **hiện tại工作thư mục(cwd)** 而非 outputDir.
// 用户 cd 到không同thư mụckhởi động写không同书，./.ainovel/rules/ 自然跟着 cwd 走;如需跨书共享，
// 放 ~/.ainovel/rules/ toàn cụcthư mục即可(其下所有 .md 都会đượctải).
func DefaultOptions(rulesFS fs.FS) LoadOptions {
	cwd, _ := os.Getwd()
	return LoadOptions{
		RulesFS: rulesFS,
		HomeRulesDir: DefaultHomeRulesDir(),
		ProjectRulesDir: DefaultProjectRulesDir(cwd),
	}
}
