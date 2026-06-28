package rules

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// LoadOptions là tham số đầu vào của Load.
//
// Tập tin không tồn tại không tính là lỗi, loader bỏ qua âm thầm; phân tích thất bại không chặn, conflicts do parser ghi vào Parsed.Conflicts.
type LoadOptions struct {
	// RulesFS là cây con assets/rules. Quy ước thư mục gốc chứa trực tiếp default.md.
	// Thường lấy qua fs.Sub(embedFS, "rules"); nil nghĩa là bỏ qua quy tắc tích hợp.
	RulesFS fs.FS

	// HomeRulesDir là thư mục ~/.ainovel/rules/; loader quét tất cả .md cấp gốc bên dưới (merge theo thứ tự từ điển tên tập tin). Rỗng nghĩa là bỏ qua.
	HomeRulesDir string

	// ProjectRulesDir là thư mục ./.ainovel/rules/ (phản chiếu toàn cục, cũng quét tất cả .md cấp gốc bên dưới). Rỗng nghĩa là bỏ qua.
	ProjectRulesDir string
}

// Load đọc theo thứ tự Default → Global → Project, trả về danh sách Parsed đã sắp xếp tăng dần.
//
// Sau khi nhận giá trị trả về, merger chỉ cần merge theo thứ tự danh sách, cái sau ghi đè cái trước.
// Không đưa vào tải hai giai đoạn — các lớp mở rộng như Genre/Learned không mở lỗ trước khi thực sự có nội dung.
func Load(opts LoadOptions) []Parsed {
	var layers []Parsed
	if p, ok := readFromFS(opts.RulesFS, "default.md", SourceDefault, "assets/rules/default.md"); ok {
		layers = append(layers, p)
	}
	layers = append(layers, readDirFromDisk(opts.HomeRulesDir, SourceGlobal)...)
	layers = append(layers, readDirFromDisk(opts.ProjectRulesDir, SourceProject)...)
	return layers
}

// readFromFS đọc và phân tích từ fs.FS; tập tin không tồn tại trả về (Parsed{}, false).
// displayPath dùng cho Parsed.Source (để hiển thị dưới dạng "assets/rules/..." trong sources/conflicts).
func readFromFS(fsys fs.FS, name string, kind SourceKind, displayPath string) (Parsed, bool) {
	if fsys == nil {
		return Parsed{}, false
	}
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		// Tập tin không tồn tại bỏ qua âm thầm; lỗi khác cũng không chặn (thiết kế loader không báo lỗi)
		if errors.Is(err, fs.ErrNotExist) || os.IsNotExist(err) {
			return Parsed{}, false
		}
		// Ít lỗi IO: phơi bày dưới dạng parse_error, tránh âm thầm
		return Parsed{
			Source: displayPath,
			Kind:   kind,
			Conflicts: []Conflict{{
				Source: displayPath,
				Kind:   ConflictParseError,
				Detail: "Đọc thất bại: " + err.Error(),
			}},
		}, true
	}
	return Parse(displayPath, kind, data), true
}

// readFromDisk đọc và phân tích từ đường dẫn tuyệt đối; đường dẫn rỗng hoặc tập tin không tồn tại trả về (Parsed{}, false).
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
			Kind:   kind,
			Conflicts: []Conflict{{
				Source: absPath,
				Kind:   ConflictParseError,
				Detail: "Đọc thất bại: " + err.Error(),
			}},
		}, true
	}
	return Parse(absPath, kind, data), true
}

// readDirFromDisk quét tất cả tập tin .md cấp gốc trong thư mục (thứ tự từ điển tên tập tin), phân tích từng cái thành Parsed.
// Thứ tự từ điển đảm bảo thứ tự merge của nhiều tập tin cùng cấp ổn định, dễ dự đoán (cái sau ghi đè cái trước).
// Bỏ qua thư mục con và tập tin ẩn/tạm của trình soạn thảo bắt đầu bằng . (như macOS ._x.md, emacs .#x.md),
// tránh đưa nội dung nhị phân của tập tin bẩn vào LLM như văn bản ưu tiên.
// Đường dẫn rỗng hoặc thư mục không tồn tại trả về nil (bỏ qua âm thầm, nhất quán với thiếu tập tin đơn);
// Thư mục tồn tại nhưng đọc thất bại (quyền / đường dẫn thực chất là tập tin) phơi bày ConflictParseError, không âm thầm nuốt lỗi —
// nhất quán với hợp đồng dung thứ của readFromFS / readFromDisk.
// Không đệ quy thư mục con — giữ phẳng, tránh đưa vào cấp bậc ẩn.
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
			Kind:   kind,
			Conflicts: []Conflict{{
				Source: dir,
				Kind:   ConflictParseError,
				Detail: "Đọc thư mục quy tắc thất bại: " + err.Error(),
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

// ainovelDirName là tên dotdir chung của ainovel ở cả hai cấp user/project.
// Toàn cục ~/.ainovel/rules/ và dự án ./.ainovel/rules/ đối xứng qua đây.
const ainovelDirName = ".ainovel"

// DefaultProjectRulesDir ghép đường dẫn tuyệt đối của ./.ainovel/rules/ (dựa trên thư mục dự án đã cho).
// Bên gọi truyền thư mục gốc dự án, tránh phụ thuộc cwd bên trong loader; phản chiếu DefaultHomeRulesDir.
func DefaultProjectRulesDir(projectDir string) string {
	if projectDir == "" {
		return ""
	}
	return filepath.Join(projectDir, ainovelDirName, "rules")
}

// DefaultHomeRulesDir ghép đường dẫn tuyệt đối của thư mục ~/.ainovel/rules/.
// Phân tích home thất bại trả về chuỗi rỗng (bên gọi dựa vào đó để bỏ qua nguồn này).
func DefaultHomeRulesDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ainovelDirName, "rules")
}

// homeRulesReadme là ghi chú ghi vào ~/.ainovel/rules/README.txt khi hướng dẫn lần đầu.
// Cố ý dùng hậu tố .txt thay vì .md — loader chỉ quét .md, ghi chú này sẽ không bị đưa vào LLM như quy tắc.
const homeRulesReadme = `Đây đặt ưu tiên viết toàn cục, có hiệu lực xuyên suốt mọi sách.

Đơn giản nhất: tạo một tập tin .md (như my-style.md), viết ưu thích bằng lời nói thường —
không cần bất kỳ định dạng nào, không cần YAML:

    # Nhân vật
    - Nhân vật chính Lâm Trần đừng viết thành thánh nữ, ngoài lạnh trong nóng là được
    # Phong cách
    - Dùng nhiều cảm nhận cơ thể (đốt ngón tay trắng bệch) thay thế nhãn cảm xúc (căng thẳng)
    - Đối thoại đừng quá trang trọng

Những thứ này sẽ được giao nguyên trạng cho editor để xem xét theo ngữ nghĩa. Nhiều .md merge theo thứ tự từ điển tên tập tin;
tập tin ẩn bắt đầu bằng dấu chấm, tập tin không phải .md đều bị bỏ qua (vì vậy README.txt này không bị coi là quy tắc).

Nâng cao (tùy chọn): muốn kiểm tra cơ học cứng, xác định như "số từ / từ cấm",
có thể thêm một đoạn YAML front matter ở đầu tập tin — commit_chapter sẽ đếm từng từ, báo lỗi cưỡng bức:

    ---
    chapter_words: 3000-6000          # Phạm vi số từ chương
    forbidden_phrases: ["đến mức nào đó"]  # Cụm từ cấm, xuất hiện là báo lỗi
    fatigue_words: {không_nhịn: 1}           # Từ mệt mỏi, vượt ngưỡng mỗi chương thì cảnh báo
    ---
    (Phía dưới viết ưu thích lời nói thường như bình thường)

Không viết cũng không sao: cơ sở cơ học của câu sáo AI phổ biến, từ mệt mỏi đã tích hợp sẵn, dùng ngay.

Ưu tiên nạp (cao → thấp): ./.ainovel/rules/*.md (sách này) > ~/.ainovel/rules/*.md (ở đây) > mặc định tích hợp
`

// EnsureHomeRulesDir cố gắng tạo thư mục ~/.ainovel/rules/ và ghi README.txt hướng dẫn,
// để người dùng phát hiện điểm mở rộng ưu tiên toàn cục này, biết cách viết.
// nice-to-have, không phải đường dẫn quan trọng: phân tích home thất bại hoặc ghi lỗi đều âm thầm bỏ qua, tuyệt đối không chặn khởi động.
func EnsureHomeRulesDir() {
	if dir := DefaultHomeRulesDir(); dir != "" {
		_ = ensureRulesDirAt(dir)
	}
}

// ensureRulesDirAt tạo thư mục và ghi README.txt thành mẫu hướng dẫn hiện tại, là lõi kiểm thử được của EnsureHomeRulesDir.
// README.txt là tập tin hướng dẫn do hệ thống tạo (ưu tiên người dùng ghi trong *.md, nó không bị loader nạp), mỗi lần đều ghi đè thành
// mẫu mới nhất — không giữ nội dung cũ, nên không cần bất kỳ logic tương thích phiên bản nào.
func ensureRulesDirAt(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "README.txt"), []byte(homeRulesReadme), 0o644)
}

// DefaultOptions cấu trúc LoadOptions thông dụng dựa trên thư mục làm việc hiện tại.
//
// Phù hợp để Host gọi một lần khi khởi động, để ContextTool / CommitChapterTool tái sử dụng cùng một cấu hình.
// Khi phân tích cwd thất bại, ProjectRulesDir để trống (loader sẽ bỏ qua nguồn này).
//
// Ngữ nghĩa đường dẫn: ProjectRulesDir gắn với **thư mục làm việc hiện tại (cwd)** chứ không phải outputDir.
// Người dùng cd đến thư mục khác để khởi động viết sách khác, ./.ainovel/rules/ tự nhiên theo cwd; nếu cần chia sẻ liên sách,
// đặt vào ~/.ainovel/rules/ thư mục toàn cục là được (tất cả .md bên dưới đều sẽ được nạp).
func DefaultOptions(rulesFS fs.FS) LoadOptions {
	cwd, _ := os.Getwd()
	return LoadOptions{
		RulesFS:         rulesFS,
		HomeRulesDir:    DefaultHomeRulesDir(),
		ProjectRulesDir: DefaultProjectRulesDir(cwd),
	}
}
