package emailnotification

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"slices"
	"text/template"
	"text/template/parse"
)

// errUnsupportedTemplateSyntax is returned for syntax outside ADR-041's
// allowed set. The set is limited to what cannot fail at execution once
// params have exactly the declared keys, so every template mistake fails
// at startup instead of in an untaken branch at send time.
var errUnsupportedTemplateSyntax = errors.New("unsupported email template syntax")

var errSubjectTemplateHasLineBreak = errors.New("email subject template contains a line break")

// conditionFuncs maps each function allowed in an if condition to a check
// of its argument count. With only string arguments none of them can fail.
var conditionFuncs = map[string]func(args int) bool{
	"eq":  func(args int) bool { return args >= 2 },
	"ne":  func(args int) bool { return args == 2 },
	"not": func(args int) bool { return args == 1 },
	"and": func(args int) bool { return args >= 1 },
	"or":  func(args int) bool { return args >= 1 },
}

// parseTemplate parses text as a single template and rejects define and
// block. A define named like the template itself replaces it and leaves one
// template, so the text is parsed under a second name as well: a define
// can match at most one of the two names, so one of the parses always
// ends up with more than one template.
func parseTemplate(name, text string) (*template.Template, error) {
	t, err := template.New(name).Option("missingkey=error").Parse(text)
	if err != nil {
		return nil, fmt.Errorf("parse email %s template: %w", name, err)
	}
	renamed, err := template.New(name + "-renamed").Parse(text)
	if err != nil {
		return nil, fmt.Errorf("parse email %s template: %w", name, err)
	}
	if len(t.Templates()) > 1 || len(renamed.Templates()) > 1 {
		return nil, fmt.Errorf("%w: define or block in the %s", errUnsupportedTemplateSyntax, name)
	}
	return t, nil
}

// checkReferencedKeys requires the keys referenced across the templates to
// be exactly keys (sorted), so neither an undeclared nor an unused key gets
// through.
func checkReferencedKeys(keys []string, templates ...*template.Template) error {
	referenced := map[string]struct{}{}
	for _, t := range templates {
		refs, err := referencedKeys(t)
		if err != nil {
			return err
		}
		maps.Copy(referenced, refs)
	}
	if got := slices.Sorted(maps.Keys(referenced)); !slices.Equal(got, keys) {
		return fmt.Errorf("%w: declared %q, referenced %q", errInvalidTemplateKeys, keys, got)
	}
	return nil
}

// referencedKeys returns the keys t references as {{.key}}, in every branch
// whether or not it runs for some params.
func referencedKeys(t *template.Template) (map[string]struct{}, error) {
	keys := map[string]struct{}{}
	if err := collectList(t.Root, keys); err != nil {
		return nil, err
	}
	return keys, nil
}

func collectList(list *parse.ListNode, keys map[string]struct{}) error {
	if list == nil {
		return nil
	}
	for _, node := range list.Nodes {
		if err := collectNode(node, keys); err != nil {
			return err
		}
	}
	return nil
}

func collectNode(node parse.Node, keys map[string]struct{}) error {
	switch n := node.(type) {
	case *parse.TextNode, *parse.CommentNode:
		return nil
	case *parse.ActionNode:
		cmd, err := singleCommand(n.Pipe)
		if err != nil {
			return err
		}
		if len(cmd.Args) != 1 {
			return fmt.Errorf("%w: %s", errUnsupportedTemplateSyntax, n)
		}
		return collectField(cmd.Args[0], keys)
	case *parse.IfNode:
		if err := collectCondition(n.Pipe, keys); err != nil {
			return err
		}
		if err := collectList(n.List, keys); err != nil {
			return err
		}
		return collectList(n.ElseList, keys)
	default:
		return fmt.Errorf("%w: %s", errUnsupportedTemplateSyntax, node)
	}
}

func singleCommand(pipe *parse.PipeNode) (*parse.CommandNode, error) {
	if len(pipe.Decl) > 0 || len(pipe.Cmds) != 1 {
		return nil, fmt.Errorf("%w: %s", errUnsupportedTemplateSyntax, pipe)
	}
	return pipe.Cmds[0], nil
}

// collectCondition accepts {{if .key}} or a call of conditionFuncs whose
// arguments are keys and string literals.
func collectCondition(pipe *parse.PipeNode, keys map[string]struct{}) error {
	cmd, err := singleCommand(pipe)
	if err != nil {
		return err
	}
	fn, ok := cmd.Args[0].(*parse.IdentifierNode)
	if !ok {
		if len(cmd.Args) != 1 {
			return fmt.Errorf("%w: %s", errUnsupportedTemplateSyntax, cmd)
		}
		return collectField(cmd.Args[0], keys)
	}
	argsOK, ok := conditionFuncs[fn.Ident]
	if !ok || !argsOK(len(cmd.Args)-1) {
		return fmt.Errorf("%w: %s", errUnsupportedTemplateSyntax, cmd)
	}
	for _, arg := range cmd.Args[1:] {
		if _, ok := arg.(*parse.StringNode); ok {
			continue
		}
		if err := collectField(arg, keys); err != nil {
			return err
		}
	}
	return nil
}

func collectField(arg parse.Node, keys map[string]struct{}) error {
	f, ok := arg.(*parse.FieldNode)
	// Every value is a string, so .key.sub can never resolve.
	if !ok || len(f.Ident) != 1 {
		return fmt.Errorf("%w: %s", errUnsupportedTemplateSyntax, arg)
	}
	keys[f.Ident[0]] = struct{}{}
	return nil
}

// checkSubjectText rejects a line break written in the subject template,
// in every branch, because the subject becomes a mail header (ADR-041).
// Line breaks from params are caught when rendering.
func checkSubjectText(list *parse.ListNode) error {
	if list == nil {
		return nil
	}
	for _, node := range list.Nodes {
		switch n := node.(type) {
		case *parse.TextNode:
			if bytes.ContainsAny(n.Text, "\r\n") {
				return errSubjectTemplateHasLineBreak
			}
		case *parse.IfNode:
			if err := checkSubjectText(n.List); err != nil {
				return err
			}
			if err := checkSubjectText(n.ElseList); err != nil {
				return err
			}
		}
	}
	return nil
}
