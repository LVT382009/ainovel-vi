package tools

import (
	"testing"

	"github.com/voocel/ainovel-cli/internal/domain"
)

func TestParsePremiseSections(t *testing.T) {
	premise := `# Premise

## 题材和基调
东方玄幻，冷硬trưởng thành.

## 题材定位
东方玄幻nâng cấp流，面向追求爽点和quan hệ推进的độc giả.

## lõixung đột
主角phải在宗门quy tắc与个人良知之间做chọn lọc.

## 中期转向
旧有修炼路线失效，phải转向禁术体系.
`

	sections := parsePremiseSections(premise)
	if sections["题材和基调"] == "" {
		t.Fatalf("expected 题材和基调 section, got %+v", sections)
	}
	if sections["题材定位"] == "" {
		t.Fatalf("expected 题材定位 section, got %+v", sections)
	}
	if sections["lõixung đột"] == "" {
		t.Fatalf("expected lõixung đột section, got %+v", sections)
	}
	if sections["trongđoạnbước ngoặt"] == "" {
		t.Fatalf("expected trong期转向 alias normalized to trongđoạnbước ngoặt, got %+v", sections)
	}
}

func TestPremiseStructure(t *testing.T) {
	premise := `## 题材和基调
nâng cấp流，偏冷硬.

## 题材定位
nâng cấp流

## lõixung đột
xung đột

## 主角mục tiêu
mục tiêu

## 终局方向
终局

## 写作禁区
禁区

## khác biệt化卖点
卖点

## khác biệt化móc nối
móc nối

## lõi兑现cam kết
兑现

## 故事引擎
引擎

## 中đoạnbước ngoặt
bước ngoặt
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
	premise := `## 题材和基调
单tập高压营救.

## 题材定位
短篇高密度冒险.

## lõixung đột
主角phải在一夜内救出人质.

## 主角mục tiêu
救出人质并活着rời.

## kết方向
xongnhiệm vụ但付出cái giá.

## 写作禁区
不mở rộngtrưởng thành期连载.

## khác biệt化卖点
时限áp lực与liên tục反转.

## khác biệt化móc nối
每次chọn lọc都缩短救援时间.

## lõi兑现cam kết
紧迫感,抉择与反转.

## 本作为什么适合短篇/单tập收束
lõimâu thuẫn和人物chuỗi线都能在单次nhiệm vụ中xong.
`

	structure := premiseStructure(premise, domain.PlanningTierShort)
	if ready, _ := structure["template_ready"].(bool); !ready {
		t.Fatalf("expected short template_ready, got %+v", structure)
	}
}
