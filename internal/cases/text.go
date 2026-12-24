package cases

import "unicode/utf8"

// BoundText retains complete code points and makes clipping explicit to callers.
func BoundText(text string, limit int) (string, bool) {
	if utf8.RuneCountInString(text) <= limit {
		return text, false
	}
	if limit < 1 {
		return "", true
	}
	count := 0
	for index := range text {
		if count == limit {
			return text[:index], true
		}
		count++
	}
	return text, false
}

func boundAttempt(a Attempt) Attempt {
	var clipped bool
	a.Title, clipped = BoundText(a.Title, 2000)
	a.Truncated = a.Truncated || clipped
	a.Asked, clipped = BoundText(a.Asked, 2000)
	a.Truncated = a.Truncated || clipped
	a.Returned, clipped = BoundText(a.Returned, 2000)
	a.Truncated = a.Truncated || clipped
	if a.Error != nil {
		bounded := *a.Error
		bounded.Detail, clipped = BoundText(bounded.Detail, 2000)
		a.Error = &bounded
		a.Truncated = a.Truncated || clipped
	}
	return a
}
