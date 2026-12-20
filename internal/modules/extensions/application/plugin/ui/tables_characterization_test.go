package plugin_ui

// Characterization of the plugin UI's fixed tables (refactor step S-18b, part (b), which turns
// them from package variables into functions): every component's props (type, default, required,
// shorthand and what its validation accepts), the webview slots and the names and values the DOM
// sanitizer refuses. Rewrite the golden file only on purpose:
//
//	go test ./internal/modules/extensions/application/plugin/ui -run Characterization -update-golden

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite the golden files of the characterization tests")

// componentPropTables names each component's table.
func componentPropTables() []struct {
	name  string
	props []ComponentProp
} {
	return []struct {
		name  string
		props []ComponentProp
	}{
		{"divComponentProps", divComponentProps()},
		{"flexComponentProps", flexComponentProps()},
		{"stackComponentProps", stackComponentProps()},
		{"textComponentProps", textComponentProps()},
		{"buttonComponentProps", buttonComponentProps()},
		{"anchorComponentProps", anchorComponentProps()},
		{"inputComponentProps", inputComponentProps()},
		{"selectComponentProps", selectComponentProps()},
		{"checkboxComponentProps", checkboxComponentProps()},
		{"radioGroupComponentProps", radioGroupComponentProps()},
		{"switchComponentProps", switchComponentProps()},
		{"cssComponentProps", cssComponentProps()},
		{"tooltipComponentProps", tooltipComponentProps()},
		{"modalComponentProps", modalComponentProps()},
		{"dropdownMenuComponentProps", dropdownMenuComponentProps()},
		{"dropdownMenuItemComponentProps", dropdownMenuItemComponentProps()},
		{"dropdownMenuSeparatorComponentProps", dropdownMenuSeparatorComponentProps()},
		{"dropdownMenuLabelComponentProps", dropdownMenuLabelComponentProps()},
		{"popoverComponentProps", popoverComponentProps()},
		{"aComponentProps", aComponentProps()},
		{"pComponentProps", pComponentProps()},
		{"alertComponentProps", alertComponentProps()},
		{"tabsComponentProps", tabsComponentProps()},
		{"tabsTriggerComponentProps", tabsTriggerComponentProps()},
		{"tabsContentComponentProps", tabsContentComponentProps()},
		{"badgeComponentProps", badgeComponentProps()},
		{"tabsListComponentProps", tabsListComponentProps()},
		{"spanComponentProps", spanComponentProps()},
		{"imgComponentProps", imgComponentProps()},
	}
}

// validationSamples are values of every JavaScript type, as goja exports them.
var validationSamples = []struct {
	name  string
	value interface{}
}{
	{"nil", nil},
	{"string", "s"},
	{"float64", float64(1.5)},
	{"int64", int64(1)},
	{"bool", true},
	{"object", map[string]interface{}{"a": 1}},
	{"array", []interface{}{"a"}},
	{"func", func() {}},
}

func TestCharacterizationPluginUITables(t *testing.T) {
	var b strings.Builder
	b.WriteString("== component props\n")
	for _, table := range componentPropTables() {
		fmt.Fprintf(&b, "%s (%d)\n", table.name, len(table.props))
		for _, p := range table.props {
			fmt.Fprintf(&b, "  %s type=%s required=%v shorthand=%v default=%#v", p.Name, p.Type, p.Required, p.OptionalFirstArg, p.Default)
			if p.Validate == nil {
				b.WriteString(" validate=none\n")
				continue
			}
			b.WriteString(" validate:")
			for _, s := range validationSamples {
				if err := p.Validate(s.value); err != nil {
					fmt.Fprintf(&b, " %s=%q", s.name, err.Error())
				} else {
					fmt.Fprintf(&b, " %s=ok", s.name)
				}
			}
			b.WriteString("\n")
		}
	}

	b.WriteString("== webview slots\n")
	for _, slot := range WebviewSlots() {
		fmt.Fprintf(&b, "%s\n", slot)
	}

	b.WriteString("== dangerous names (attribute, property)\n")
	names := []string{"onclick", "ONCLICK", "onClick", "ondblclick", "onmousedown", "onmouseup", "onmouseover",
		"onmousemove", "onmouseout", "onkeydown", "onkeyup", "onkeypress", "onload", "onunload", "onabort",
		"onerror", "onresize", "onscroll", "onblur", "onchange", "onfocus", "onreset", "onselect", "onsubmit",
		"ondrag", "ondragend", "ondragenter", "ondragleave", "ondragover", "ondragstart", "ondrop",
		"onanimationstart", "onanimationend", "onanimationiteration", "ontransitionend", "OnTransitionEnd",
		"innerhtml", "innerHTML", "outerhtml", "OUTERHTML", "onpointerdown", "class", "style", "href", "src", "", "o"}
	for _, n := range names {
		fmt.Fprintf(&b, "%q: %v %v\n", n, isDangerousAttribute(n), isDangerousProperty(n))
	}

	b.WriteString("== dangerous html\n")
	htmls := []string{"", "<b>x</b>", "<SCRIPT>x</SCRIPT>", "JavaScript:alert(1)", "<a onclick=1>", "<a ONCLICK =1>",
		"<a onclick  = 1>", "<a onclick>", "<a onanimationstart=1>", "<a ondrop=1>", "<a onpointerdown=1>", "a=b", "jj"}
	for _, h := range htmls {
		fmt.Fprintf(&b, "%q: %v\n", h, containsDangerousHTML(h))
	}
	for _, name := range []string{"onclick", "ondblclick", "onmousedown", "onmouseup", "onmouseover", "onmousemove", "onmouseout",
		"onkeydown", "onkeyup", "onkeypress", "onload", "onunload", "onabort", "onerror", "onresize", "onscroll",
		"onblur", "onchange", "onfocus", "onreset", "onselect", "onsubmit", "ondrag", "ondragend", "ondragenter",
		"ondragleave", "ondragover", "ondragstart", "ondrop", "onanimationend", "ontransitionend", "oninput"} {
		fmt.Fprintf(&b, "<x %s=1>: %v\n", name, containsDangerousHTML("<x "+name+"=1>"))
	}

	b.WriteString("== dangerous attribute values and css\n")
	for _, v := range [][2]string{{"src", "javascript:alert(1)"}, {"HREF", "  JAVASCRIPT:alert(1)"}, {"href", "data:text/html,abc"},
		{"href", "DATA:TEXT/HTML;base64,abc"}, {"src", "data:image/png;base64,abc"}, {"title", "javascript:alert(1)"}, {"src", "javascript"}} {
		fmt.Fprintf(&b, "%s=%q: %v\n", v[0], v[1], isDangerousAttributeValue(v[0], v[1]))
	}
	for _, css := range []string{"", "color: red", "background: url(JavaScript:x)", "width: EXPRESSION(1)", "-MOZ-BINDING: url(x)"} {
		fmt.Fprintf(&b, "css %q: %v\n", css, containsDangerousCSS(css))
	}

	got := []byte(b.String())
	path := filepath.Join("testdata", "plugin_ui_tables.golden")
	if *updateGolden {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, got, 0o644))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden file; run with -update-golden once on purpose")
	require.Equal(t, string(want), string(got))
}
