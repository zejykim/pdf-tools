package pdf

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// ParsePageSelection parses expressions like "1-3, 5, odd, even, last, all"
// into sorted, deduplicated 1-based page numbers and string representations.
func ParsePageSelection(expr string, totalPages int) ([]int, []string, error) {
	ordered, _, err := parsePageTokens(expr, totalPages, false)
	if err != nil {
		return nil, nil, err
	}
	seen := make(map[int]struct{}, len(ordered))
	unique := make([]int, 0, len(ordered))
	for _, p := range ordered {
		if _, ok := seen[p]; !ok {
			seen[p] = struct{}{}
			unique = append(unique, p)
		}
	}
	sort.Ints(unique)
	strs := make([]string, len(unique))
	for i, p := range unique {
		strs[i] = strconv.Itoa(p)
	}
	return unique, strs, nil
}

// ParsePageOrder parses expressions like "3, 1, 2, 4-last" or "last-1"
// while preserving exact user-specified order and duplicates for page reordering.
func ParsePageOrder(expr string, totalPages int) ([]int, []string, error) {
	return parsePageTokens(expr, totalPages, true)
}

func parsePageTokens(expr string, totalPages int, allowReverseRange bool) ([]int, []string, error) {
	if totalPages <= 0 {
		return nil, nil, fmt.Errorf("문서에 페이지가 없습니다 (totalPages=%d)", totalPages)
	}
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		return nil, nil, fmt.Errorf("페이지 범위가 비어 있습니다")
	}

	parts := strings.Split(trimmed, ",")
	pages := make([]int, 0, totalPages)

	for _, raw := range parts {
		tok := strings.ToLower(strings.TrimSpace(raw))
		if tok == "" {
			continue
		}
		switch tok {
		case "all":
			for i := 1; i <= totalPages; i++ {
				pages = append(pages, i)
			}
		case "odd":
			for i := 1; i <= totalPages; i += 2 {
				pages = append(pages, i)
			}
		case "even":
			for i := 2; i <= totalPages; i += 2 {
				pages = append(pages, i)
			}
		case "last":
			pages = append(pages, totalPages)
		default:
			if strings.Contains(tok, "-") {
				bounds := strings.Split(tok, "-")
				if len(bounds) != 2 {
					return nil, nil, fmt.Errorf("잘못된 페이지 범위 형식입니다: %q", raw)
				}
				start, err := parseEndpoint(bounds[0], totalPages)
				if err != nil {
					return nil, nil, err
				}
				end, err := parseEndpoint(bounds[1], totalPages)
				if err != nil {
					return nil, nil, err
				}
				if start <= end {
					for i := start; i <= end; i++ {
						pages = append(pages, i)
					}
				} else {
					if !allowReverseRange {
						return nil, nil, fmt.Errorf("시작 페이지(%d)가 끝 페이지(%d)보다 큽니다: %q", start, end, raw)
					}
					for i := start; i >= end; i-- {
						pages = append(pages, i)
					}
				}
			} else {
				p, err := parseEndpoint(tok, totalPages)
				if err != nil {
					return nil, nil, err
				}
				pages = append(pages, p)
			}
		}
	}

	if len(pages) == 0 {
		return nil, nil, fmt.Errorf("선택된 페이지가 없습니다: %q", expr)
	}

	strs := make([]string, len(pages))
	for i, p := range pages {
		strs[i] = strconv.Itoa(p)
	}
	return pages, strs, nil
}

func parseEndpoint(tok string, totalPages int) (int, error) {
	t := strings.ToLower(strings.TrimSpace(tok))
	if t == "last" {
		return totalPages, nil
	}
	if t == "first" {
		return 1, nil
	}
	n, err := strconv.Atoi(t)
	if err != nil {
		return 0, fmt.Errorf("유효하지 않은 페이지 번호입니다: %q", tok)
	}
	if n < 1 || n > totalPages {
		return 0, fmt.Errorf("페이지 번호 %d가 범위를 벗어났습니다 (1~%d)", n, totalPages)
	}
	return n, nil
}

