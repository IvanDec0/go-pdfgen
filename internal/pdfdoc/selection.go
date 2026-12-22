package pdfdoc

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

var (
	// ErrInvalidSelection reports malformed page selection syntax.
	ErrInvalidSelection = errors.New("pdfdoc: invalid page selection")
	// ErrSelectionOutOfRange reports a page number outside the document.
	ErrSelectionOutOfRange = errors.New("pdfdoc: page selection out of range")
)

// ParsePageSelection resolves a page selection expression into one-based page
// numbers in ascending order. An empty expression selects every page.
//
// The syntax follows the familiar pdfcpu form: comma-separated tokens with
// single pages ("2"), inclusive ranges ("1-3"), open ranges ("-3", "3-"),
// "even", "odd", "l" (last page), "l-<n>" and "l-<n>-", each optionally
// negated with "!" or "n". Tokens are evaluated left to right.
func ParsePageSelection(spec string, pageCount int) ([]int, error) {
	return parsePageSelection(spec, pageCount, true)
}

// ParsePageSelectionLenient behaves like ParsePageSelection but clamps explicit
// out-of-range page numbers instead of rejecting them.
func ParsePageSelectionLenient(spec string, pageCount int) ([]int, error) {
	return parsePageSelection(spec, pageCount, false)
}

func parsePageSelection(spec string, pageCount int, strict bool) ([]int, error) {
	if pageCount < 0 {
		return nil, fmt.Errorf("%w: negative page count", ErrInvalidSelection)
	}
	trimmed := strings.TrimSpace(spec)
	if trimmed == "" {
		out := make([]int, pageCount)
		for i := range out {
			out[i] = i + 1
		}
		return out, nil
	}
	selected := make(map[int]bool)
	for _, raw := range strings.Split(trimmed, ",") {
		token := strings.TrimSpace(raw)
		if token == "" {
			return nil, fmt.Errorf("%w: empty token", ErrInvalidSelection)
		}
		if err := applySelectionToken(token, pageCount, strict, selected); err != nil {
			return nil, err
		}
	}
	out := make([]int, 0, len(selected))
	for page := range selected {
		if selected[page] && page >= 1 && page <= pageCount {
			out = append(out, page)
		}
	}
	sort.Ints(out)
	return out, nil
}

func applySelectionToken(token string, pageCount int, strict bool, selected map[int]bool) error {
	negated := false
	body := token
	if strings.HasPrefix(body, "!") || (strings.HasPrefix(body, "n") && len(body) > 1 && body[1] != 'n') {
		// "n" is accepted as an alternative to "!" for shells where "!" is
		// awkward. "n" followed by "even"/"odd" is not valid.
		if strings.HasPrefix(body, "n") && len(body) > 1 && (body[1] == 'e' || body[1] == 'o') {
			return fmt.Errorf("%w: invalid token %q", ErrInvalidSelection, token)
		}
		negated = true
		body = body[1:]
	}
	if body == "" {
		return fmt.Errorf("%w: invalid token %q", ErrInvalidSelection, token)
	}
	switch body {
	case "even":
		for page := 2; page <= pageCount; page += 2 {
			selected[page] = !negated
		}
		return nil
	case "odd":
		for page := 1; page <= pageCount; page += 2 {
			selected[page] = !negated
		}
		return nil
	}
	if body == "l" {
		if pageCount >= 1 {
			selected[pageCount] = !negated
		}
		return nil
	}
	if strings.HasPrefix(body, "l-") {
		return applyLastPages(body, pageCount, strict, negated, selected, token)
	}
	if strings.HasPrefix(body, "-") {
		rest := body[1:]
		if rest == "" {
			return fmt.Errorf("%w: invalid token %q", ErrInvalidSelection, token)
		}
		if rest == "l" {
			for page := 1; page <= pageCount; page++ {
				selected[page] = !negated
			}
			return nil
		}
		end, err := parsePageNumber(rest)
		if err != nil {
			return fmt.Errorf("%w: invalid token %q", ErrInvalidSelection, token)
		}
		if strict && end > pageCount {
			return fmt.Errorf("%w: page %d exceeds %d", ErrSelectionOutOfRange, end, pageCount)
		}
		if end > pageCount {
			end = pageCount
		}
		for page := 1; page <= end; page++ {
			selected[page] = !negated
		}
		return nil
	}
	if strings.HasSuffix(body, "-") {
		start, err := parsePageNumber(body[:len(body)-1])
		if err != nil {
			return fmt.Errorf("%w: invalid token %q", ErrInvalidSelection, token)
		}
		if strict && start > pageCount {
			return fmt.Errorf("%w: page %d exceeds %d", ErrSelectionOutOfRange, start, pageCount)
		}
		for page := start; page <= pageCount; page++ {
			selected[page] = !negated
		}
		return nil
	}
	if idx := strings.Index(body, "-"); idx >= 0 {
		startText := body[:idx]
		endText := body[idx+1:]
		start, err := parsePageNumber(startText)
		if err != nil {
			return fmt.Errorf("%w: invalid token %q", ErrInvalidSelection, token)
		}
		end := pageCount
		if endText != "l" {
			if strings.HasPrefix(endText, "l-") {
				// #-l-# means from # through pageCount - #.
				n, err := parsePageNumber(endText[2:])
				if err != nil {
					return fmt.Errorf("%w: invalid token %q", ErrInvalidSelection, token)
				}
				end = pageCount - n
				if end < 1 {
					if strict {
						return fmt.Errorf("%w: token %q has no pages", ErrSelectionOutOfRange, token)
					}
					return nil
				}
			} else {
				end, err = parsePageNumber(endText)
				if err != nil {
					return fmt.Errorf("%w: invalid token %q", ErrInvalidSelection, token)
				}
			}
		}
		if start < 1 || start > end {
			return fmt.Errorf("%w: invalid range %q", ErrInvalidSelection, token)
		}
		if strict && end > pageCount {
			return fmt.Errorf("%w: page %d exceeds %d", ErrSelectionOutOfRange, end, pageCount)
		}
		if end > pageCount {
			end = pageCount
		}
		for page := start; page <= end; page++ {
			selected[page] = !negated
		}
		return nil
	}
	page, err := parsePageNumber(body)
	if err != nil {
		return fmt.Errorf("%w: invalid token %q", ErrInvalidSelection, token)
	}
	if strict && page > pageCount {
		return fmt.Errorf("%w: page %d exceeds %d", ErrSelectionOutOfRange, page, pageCount)
	}
	if page <= pageCount {
		selected[page] = !negated
	}
	return nil
}

func applyLastPages(body string, pageCount int, strict, negated bool, selected map[int]bool, token string) error {
	rest := body[2:]
	trailingDash := strings.HasSuffix(rest, "-")
	if trailingDash {
		rest = rest[:len(rest)-1]
	}
	if rest == "" {
		return fmt.Errorf("%w: invalid token %q", ErrInvalidSelection, token)
	}
	n, err := parsePageNumber(rest)
	if err != nil {
		return fmt.Errorf("%w: invalid token %q", ErrInvalidSelection, token)
	}
	if n < 1 {
		return fmt.Errorf("%w: invalid token %q", ErrInvalidSelection, token)
	}
	start := pageCount - n
	if start < 1 {
		if strict {
			return fmt.Errorf("%w: token %q has no pages", ErrSelectionOutOfRange, token)
		}
		start = 1
	}
	end := start
	if trailingDash {
		end = pageCount
	}
	for page := start; page <= end; page++ {
		selected[page] = !negated
	}
	return nil
}

func parsePageNumber(text string) (int, error) {
	if text == "" {
		return 0, errors.New("empty")
	}
	value, err := strconv.Atoi(text)
	if err != nil || value < 1 {
		return 0, errors.New("not a page number")
	}
	return value, nil
}

// ParseReorderOrder parses a comma-separated permutation of every page number.
func ParseReorderOrder(spec string, pageCount int) ([]int, error) {
	if strings.TrimSpace(spec) == "" {
		return nil, fmt.Errorf("%w: empty order", ErrInvalidSelection)
	}
	parts := strings.Split(spec, ",")
	if len(parts) != pageCount {
		return nil, fmt.Errorf("%w: order must list all %d pages", ErrInvalidSelection, pageCount)
	}
	seen := make(map[int]bool, pageCount)
	order := make([]int, 0, pageCount)
	for _, part := range parts {
		value, err := parsePageNumber(strings.TrimSpace(part))
		if err != nil {
			return nil, fmt.Errorf("%w: invalid page in order", ErrInvalidSelection)
		}
		if value > pageCount {
			return nil, fmt.Errorf("%w: page %d exceeds %d", ErrSelectionOutOfRange, value, pageCount)
		}
		if seen[value] {
			return nil, fmt.Errorf("%w: duplicate page %d", ErrInvalidSelection, value)
		}
		seen[value] = true
		order = append(order, value)
	}
	return order, nil
}

// ParseSplitRanges parses "1-3,5,7-9" into non-overlapping inclusive ranges.
func ParseSplitRanges(spec string, pageCount int) ([][2]int, error) {
	trimmed := strings.TrimSpace(spec)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: empty ranges", ErrInvalidSelection)
	}
	ranges := make([][2]int, 0)
	for _, raw := range strings.Split(trimmed, ",") {
		token := strings.TrimSpace(raw)
		if token == "" {
			return nil, fmt.Errorf("%w: empty range token", ErrInvalidSelection)
		}
		start, end := 0, 0
		if idx := strings.Index(token, "-"); idx >= 0 {
			if idx == 0 || idx == len(token)-1 {
				return nil, fmt.Errorf("%w: invalid range %q", ErrInvalidSelection, token)
			}
			s, err1 := parsePageNumber(token[:idx])
			e, err2 := parsePageNumber(token[idx+1:])
			if err1 != nil || err2 != nil {
				return nil, fmt.Errorf("%w: invalid range %q", ErrInvalidSelection, token)
			}
			start, end = s, e
		} else {
			value, err := parsePageNumber(token)
			if err != nil {
				return nil, fmt.Errorf("%w: invalid range %q", ErrInvalidSelection, token)
			}
			start, end = value, value
		}
		if start > end {
			return nil, fmt.Errorf("%w: range start after end in %q", ErrInvalidSelection, token)
		}
		if end > pageCount {
			return nil, fmt.Errorf("%w: page %d exceeds %d", ErrSelectionOutOfRange, end, pageCount)
		}
		ranges = append(ranges, [2]int{start, end})
	}
	// Reject overlaps.
	for i := 0; i < len(ranges); i++ {
		for j := i + 1; j < len(ranges); j++ {
			if ranges[i][0] <= ranges[j][1] && ranges[j][0] <= ranges[i][1] {
				return nil, fmt.Errorf("%w: overlapping ranges", ErrInvalidSelection)
			}
		}
	}
	return ranges, nil
}
