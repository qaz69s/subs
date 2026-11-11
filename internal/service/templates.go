package service

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/clash-sub/clash-sub/internal/generator"
	"github.com/clash-sub/clash-sub/internal/model"
	"github.com/clash-sub/clash-sub/internal/security"
)

// TemplateView adds usage info.
type TemplateView struct {
	*model.Template
	UsedBy int    `json:"used_by"`
	URL    string `json:"url"` // share link (empty without a base URL)
}

// ConfigURL returns the share link for a config token.
func (a *App) ConfigURL(token string) string {
	base := a.GetSettings().EffectiveBaseURL
	if base == "" || token == "" {
		return ""
	}
	return base + "/c/" + token
}

// ListTemplates returns all templates.
func (a *App) ListTemplates(ctx context.Context) ([]TemplateView, error) {
	ts, err := a.st.ListTemplates(ctx, nil)
	if err != nil {
		return nil, err
	}
	out := make([]TemplateView, 0, len(ts))
	for _, t := range ts {
		out = append(out, TemplateView{Template: t, URL: a.ConfigURL(t.Token)})
	}
	return out, nil
}

// GetTemplate returns one template.
func (a *App) GetTemplate(ctx context.Context, id int64) (TemplateView, error) {
	t, err := a.st.GetTemplate(ctx, nil, id)
	if err != nil {
		return TemplateView{}, mapStoreErr(err)
	}
	return TemplateView{Template: t, URL: a.ConfigURL(t.Token)}, nil
}

// EnsureTemplateTokens gives every config without one a share token.
func (a *App) EnsureTemplateTokens(ctx context.Context) error {
	ts, err := a.st.ListTemplates(ctx, nil)
	if err != nil {
		return err
	}
	for _, t := range ts {
		if t.Token != "" {
			continue
		}
		tok, err := security.NewToken(TokenBytes)
		if err != nil {
			return err
		}
		if err := a.st.SetTemplateToken(ctx, t.ID, tok); err != nil {
			return err
		}
	}
	return nil
}

// ResetTemplateToken issues a new share token; the old link stops working.
func (a *App) ResetTemplateToken(ctx context.Context, id int64) (TemplateView, error) {
	tok, err := security.NewToken(TokenBytes)
	if err != nil {
		return TemplateView{}, err
	}
	if err := a.st.SetTemplateToken(ctx, id, tok); err != nil {
		return TemplateView{}, mapStoreErr(err)
	}
	a.Bump()
	return a.GetTemplate(ctx, id)
}

// ServeConfig returns the config shared under token, or nil.
func (a *App) ServeConfig(ctx context.Context, token string) (*model.Template, error) {
	if len(token) < 16 || len(token) > 128 {
		return nil, nil
	}
	ts, err := a.st.ListTemplates(ctx, nil)
	if err != nil {
		return nil, err
	}
	for _, t := range ts {
		if t.Token != "" && security.TokenEqual(t.Token, token) {
			return t, nil
		}
	}
	return nil, nil
}

// TemplateInput creates or patches a template.
type TemplateInput struct {
	Name    *string `json:"name"`
	Format  *string `json:"format"` // mihomo (default) | dae | text
	Content *string `json:"content"`
}

// TemplateError carries validation issues for the editor.
type TemplateError struct {
	Err    *Error
	Issues []generator.Issue
}

func (e *TemplateError) Error() string { return e.Err.Message }

func validateTplInput(in TemplateInput, t *model.Template) error {
	if in.Name != nil {
		v := strings.TrimSpace(*in.Name)
		if v == "" || utf8.RuneCountInString(v) > 64 {
			return badRequest("invalid_name", "配置名称长度需在 1~64 个字符之间")
		}
		t.Name = v
	}
	if in.Format != nil {
		if !generator.IsConfigFormat(*in.Format) {
			return badRequest("invalid_format", "配置格式只能是 mihomo、dae 或 text")
		}
		if *in.Format != t.Format && in.Content == nil {
			c := t.Content
			in.Content = &c
		}
		t.Format = *in.Format
	}
	if t.Format == "" {
		t.Format = generator.CfgMihomo
	}
	if in.Content != nil {
		v := generator.ValidateConfig(t.Format, *in.Content)
		if !v.Valid {
			return &TemplateError{Err: badRequest("invalid_template", "配置校验失败，请根据提示修正"), Issues: v.Issues}
		}
		t.Content = *in.Content
	}
	return nil
}

// CreateTemplate validates and stores a template.
func (a *App) CreateTemplate(ctx context.Context, in TemplateInput) (*model.Template, error) {
	if in.Name == nil || in.Content == nil {
		return nil, badRequest("missing_fields", "请填写配置名称和内容")
	}
	t := &model.Template{}
	if err := validateTplInput(in, t); err != nil {
		return nil, err
	}
	tok, err := security.NewToken(TokenBytes)
	if err != nil {
		return nil, err
	}
	t.Token = tok
	if err := a.st.InsertTemplate(ctx, nil, t); err != nil {
		return nil, err
	}
	return t, nil
}

// UpdateTemplate patches a template. Built-in templates are read-only
// (duplicate them to customise) so the defaults are always recoverable.
func (a *App) UpdateTemplate(ctx context.Context, id int64, in TemplateInput) (*model.Template, error) {
	t, err := a.st.GetTemplate(ctx, nil, id)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	if t.Builtin {
		return nil, &Error{Status: 403, Code: "builtin_readonly", Message: "内置模板为只读，请先复制再修改"}
	}
	if err := validateTplInput(in, t); err != nil {
		return nil, err
	}
	if err := a.st.UpdateTemplate(ctx, t); err != nil {
		return nil, mapStoreErr(err)
	}
	a.Bump()
	return t, nil
}

// DeleteTemplate removes an unused, non-builtin template.
func (a *App) DeleteTemplate(ctx context.Context, id int64) error {
	t, err := a.st.GetTemplate(ctx, nil, id)
	if err != nil {
		return mapStoreErr(err)
	}
	if t.Builtin {
		return &Error{Status: 403, Code: "builtin_readonly", Message: "内置模板不能删除"}
	}
	if err := a.st.DeleteTemplate(ctx, id); err != nil {
		return mapStoreErr(err)
	}
	a.Bump()
	return nil
}
