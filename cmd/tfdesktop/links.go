package main

import (
	"net/url"
	"strings"
	"unicode"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"

	"github.com/CarlOpenLab/beacon/locales"
)

// Mygo hit-tests visible rows, but Text joins soft wraps across the viewport edge.
func longerTerminalURL(link, text string) string {
	var found string
	for {
		_, rest, ok := strings.Cut(text, link)
		if !ok {
			return found
		}
		text = rest
		if i := strings.IndexFunc(rest, func(r rune) bool {
			return unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune("\"'<>`\\，。；：！？、（）【】《》「」『』", r)
		}); i >= 0 {
			rest = rest[:i]
		}
		candidate := link + rest
		var depth [3]int
		for i, r := range candidate {
			if k := strings.IndexRune("([{", r); k >= 0 {
				depth[k]++
			} else if k := strings.IndexRune(")]}", r); k >= 0 {
				if depth[k] == 0 {
					candidate = candidate[:i]
					break
				}
				depth[k]--
			}
		}
		candidate = strings.TrimRight(candidate, ".,;:!?")
		if len(candidate) <= len(link) || found != "" && candidate != found {
			return ""
		}
		u, err := url.Parse(candidate)
		if err != nil || u.Hostname() == "" || u.User != nil {
			return ""
		}
		found = candidate
	}
}

func (w *window) openTerminalLink(tb *tab, link string) bool {
	if !strings.HasPrefix(link, "https://") && !strings.HasPrefix(link, "http://") {
		return false
	}
	full := longerTerminalURL(link, tb.term.Text())
	if full == "" {
		return false
	}
	// OpenLink also receives explicit OSC 8 targets. Never silently substitute one.
	choice, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent: w.win, Type: mygo.MessageQuestion, Message: locales.LinkLonger(),
		Detail:       full + "\n\n" + link,
		Buttons:      []string{locales.LinkFull(), locales.LinkOriginal(), locales.LinkCopy(), locales.ActionCancel()},
		CancelButton: 3,
	})
	if err == nil {
		switch choice.Button {
		case 0:
			err = mygo.Shell.OpenExternal(full)
		case 1:
			return false
		case 2:
			err = mygo.Clipboard.Write(transfer.TextData(full))
		}
	}
	if err != nil {
		w.setNotice(locales.LinkFailed())
	}
	return true
}
