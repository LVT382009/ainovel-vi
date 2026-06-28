package tools

import (
	"testing"

	"github.com/ainovel-vi/ainovel-cli/internal/domain"
)

func TestParsePremiseSections(t *testing.T) {
	premise := `# Premise

## Thể loại và Câu điệu
Huyền hiệp phương Đông, trưởng thành lạnh lùng.

## Định vị thể loại
Huyền hiệp phương Đông nâng cấp, dành cho độc giả tìm kiếm điểm mạnh và đẩy tiến quan hệ.

## Xung đột cốt lõi
Nhân vật chính phải lựa chọn giữa quy tắc tông môn và lương tri cá nhân.

## Chuyển hướng giai đoạn giữa
Lộ truyền tu luyện cũ đã hỏng, phải chuyển sang hệ thống cấm thuật.
`

	sections := parsePremiseSections(premise)
	if sections["Thể loại và Câu điệu"] == "" {
		t.Fatalf("expected Thể loại và Câu điệu section, got %+v", sections)
	}
	if sections["Định vị thể loại"] == "" {
		t.Fatalf("expected Định vị thể loại section, got %+v", sections)
	}
	if sections["Xung đột cốt lõi"] == "" {
		t.Fatalf("expected Xung đột cốt lõi section, got %+v", sections)
	}
	if sections["Chuyển hướng giữa đoạn"] == "" {
		t.Fatalf("expected Chuyển hướng giai đoạn giữa alias normalized to Chuyển hướng giữa đoạn, got %+v", sections)
	}
}

func TestPremiseStructure(t *testing.T) {
	premise := `## Thể loại và Câu điệu
Nâng cấp, thiên lạnh cứng.

## Định vị thể loại
Nâng cấp

## Xung đột cốt lõi
Xung đột

## Mục tiêu nhân vật chính
Mục tiêu

## Hướng kết thúc
Kết thúc

## Cấm kỵ viết
Cấm kỵ

## Điểm bán hàng khác biệt
Điểm bán

## Móc khác biệt
Móc

## Lời hứa cốt lõi
Hứa hẹn

## Động cơ truyện
Động cơ

## Chuyển hướng giữa đoạn
Chuyển hướng
`

	structure := premiseStructure(premise, domain.PlanningTierMid)
	if ready, _ := structure["template_ready"].(bool); !ready {
		t.Fatalf("expected template_ready, got %+v", structure)
	}
	missing, _ := structure["missing"].([]string)
	if len(missing) != 0 {
		t.Fatalf("expected no missing headings, got %+v", missing)
	}
}

func TestPremiseStructureShortAcceptsLegacyHeadingAlias(t *testing.T) {
	premise := `## Thể loại và Câu điệu
Đơn tập cao áp cứu nan.

## Định vị thể loại
Phiêu lưu mật độ cao ngắn.

## Xung đột cốt lõi
Nhân vật chính phải cứu con vật trong một đêm.

## Mục tiêu nhân vật chính
Cứu con vật và rời đi sống sót.

## Hướng kết
Hoàn thành nhiệm vụ nhưng phải trả giá.

## Cấm kỵ viết
Không mở rộng thành truyện dài kỳ.

## Điểm bán hàng khác biệt
Áp lực thời hạn và đảo liên tục.

## Móc khác biệt
Mỗi lựa chọn đều rút ngắn thời gian cứu hộ.

## Lời hứa cốt lõi
Cảm giác cấp bách, lựa chọn và đảo ngược.

## Vì sao tác phẩm này phù hợp ngắn/đơn tập kết thúc
Mâu thuẫn cốt lõi và cung nhân vật đều có thể hoàn thành trong một nhiệm vụ.
`

	structure := premiseStructure(premise, domain.PlanningTierShort)
	if ready, _ := structure["template_ready"].(bool); !ready {
		t.Fatalf("expected short template_ready, got %+v", structure)
	}
}
