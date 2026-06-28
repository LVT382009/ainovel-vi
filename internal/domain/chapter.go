package domain

import (
	"fmt"
	"unicode/utf8"
)

// ReviewInterval khoảng đánh giá toàn cục (kích hoạt mỗi N chương).
const ReviewInterval = 5

// ShouldReview dựa trên số chương đã hoàn thành xác định có cần đánh giá toàn cục không (chế độ truyện ngắn/trung bình).
func ShouldReview(completedCount int) (bool, string) {
	if completedCount > 0 && completedCount%ReviewInterval == 0 {
		return true, fmt.Sprintf("đã hoàn thành %d chương, kích hoạt đánh giá toàn cục", completedCount)
	}
	return false, ""
}

// ShouldArcReview trong chế độ truyện dài xác định có cần đánh giá cấp arc/cấp quyển không.
func ShouldArcReview(isArcEnd, isVolumeEnd bool, volume, arc int) (bool, string) {
	if isVolumeEnd {
		return true, fmt.Sprintf("quyển %d arc %d kết thúc (kết thúc quyển), kích hoạt đánh giá cấp arc+cấp quyển", volume, arc)
	}
	if isArcEnd {
		return true, fmt.Sprintf("quyển %d arc %d kết thúc, kích hoạt đánh giá cấp arc", volume, arc)
	}
	return false, ""
}

// WordCount tính số từ theo rune.
func WordCount(content string) int {
	return utf8.RuneCountInString(content)
}
