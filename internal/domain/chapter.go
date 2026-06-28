package domain

import (
	"fmt"
	"unicode/utf8"
)

// ReviewInterval 全局xem xét间隔（每 N 章kích hoạt一次）.
const ReviewInterval = 5

// ShouldReview 根据đãhoàn thànhchương数判断是否cần全局xem xét（短篇/trong篇模式）.
func ShouldReview(completedCount int) (bool, string) {
	if completedCount > 0 && completedCount%ReviewInterval == 0 {
		return true, fmt.Sprintf("đãhoàn thành %d 章，kích hoạt全局xem xét", completedCount)
	}
	return false, ""
}

// ShouldArcReview 长篇模式下判断是否cần弧级/卷级评审.
func ShouldArcReview(isArcEnd, isVolumeEnd bool, volume, arc int) (bool, string) {
	if isVolumeEnd {
		return true, fmt.Sprintf("第 %d 卷第 %d 弧kết thúc（卷kết thúc），kích hoạt弧级+卷级评审", volume, arc)
	}
	if isArcEnd {
		return true, fmt.Sprintf("第 %d 卷第 %d 弧kết thúc，kích hoạt弧级评审", volume, arc)
	}
	return false, ""
}

// WordCount 按 rune 计算字数.
func WordCount(content string) int {
	return utf8.RuneCountInString(content)
}
