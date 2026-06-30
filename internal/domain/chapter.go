package domain

import (
	"fmt"
	"unicode/utf8"
)

// ReviewInterval toàn cục xem xét khoảng (mỗi N chương kích hoạt một lần).
const ReviewInterval = 5

// ShouldReview dựa theo số chương đã hoàn thành xem xét có cần toàn cục xem xét hay không (chế độ ngắn/trung).
func ShouldReview(completedCount int) (bool, string) {
	if completedCount > 0 && completedCount%ReviewInterval == 0 {
		return true, fmt.Sprintf("đã hoàn thành %d chương, kích hoạt toàn cục xem xét", completedCount)
	}
	return false, ""
}

// ShouldArcReview chế độ trường thiên xem xét có cần xem xét cấp chuỗi/tập hay không.
func ShouldArcReview(isArcEnd, isVolumeEnd bool, volume, arc int) (bool, string) {
	if isVolumeEnd {
		return true, fmt.Sprintf("tập %d chuỗi %d kết thúc (tập kết thúc), kích hoạt xem xét cấp chuỗi + cấp tập", volume, arc)
	}
	if isArcEnd {
		return true, fmt.Sprintf("tập %d chuỗi %d kết thúc, kích hoạt xem xét cấp chuỗi", volume, arc)
	}
	return false, ""
}

// WordCount theo rune tính số từ.
func WordCount(content string) int {
	return utf8.RuneCountInString(content)
}
