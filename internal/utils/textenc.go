package utils

import (
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// DecodeText giai ma byte tep van ban do nguoi dung cung cap thanh UTF-8: khi UTF-8 khong hop le
// thi chuyen ma theo GB18030 (sieurst GBK)——tep txt tieu thuyet trung quoc lan luoi mang da so la ma GBK,
// doc truc tiep thanh UTF-8 se toan ky tu loi. Day byte khong phai GBK se duoc bo giai ma thay bang
// U+FFFD (nguyen la ky tu loi roi, do lenh goi phuong bac so khong trung huong dan nguoi dung). Cuoi
// cung loai bo BOM cua UTF-8 (neu khong thi doi chieu dong dau se mang theo).
func DecodeText(data []byte) string {
	if !utf8.Valid(data) {
		if decoded, err := simplifiedchinese.GB18030.NewDecoder().Bytes(data); err == nil {
			data = decoded
		}
	}
	return strings.TrimPrefix(string(data), "\uFEFF")
}
