package utils

import (
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// DecodeText 把用户提供văn bảntệpbytegiải mã为 UTF-8:bất hợp pháp UTF-8 时按 GB18030
//(GBK 超集)转码 — — mạng流传trong文tiểu thuyết txt 大量为 GBK mã hóa，trực tiếp当 UTF-8 读
// 全是乱码.非 GBK bytechuỗi会đượcgiải mã器thay thế为 U+FFFD(本就是乱码，由调用方
// 零命trongphòng hờ报错引导用户).最sau剥离 UTF-8 BOM(否则行首khớp会带上它).
func DecodeText(data []byte) string {
	if !utf8.Valid(data) {
		if decoded, err := simplifiedchinese.GB18030.NewDecoder().Bytes(data); err == nil {
			data = decoded
		}
	}
	return strings.TrimPrefix(string(data), "\uFEFF")
}
