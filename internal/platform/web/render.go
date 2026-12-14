// Package web 是与业务无关的 HTTP 公共层：模板渲染、静态资源、中间件。
// 它不认识"商品""采购单"，只认识"有个页面要渲染成 HTML"。
package web

import (
	"embed"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"path"
	"strings"
)

// embed 指令把 templates/ 和 static/ 目录下的文件**编译进可执行文件**。
//
// 部署价值：Linux 上只需要拷一个二进制，不用担心"服务器上少了模板文件"，
// 也不会因为工作目录不对导致 template: no such file。
//
// 注意 embed 的路径是相对本文件所在目录，所以只能是当前包目录下的子目录，
// 不能写 "../templates"（这是编译期限制，不是权限问题）。
//
//go:embed templates admin_templates static
var assets embed.FS

const (
	templatesDir = "templates"
	layoutFile   = "layout.html"

	// 系统管理端（8081）有自己的页面与外壳：导航是"账套/用户/角色"，
	// 与业务端的"商品/采购/库存"完全不同，共用一套 layout 只会让两边都堆满互斥的 if。
	adminTemplatesDir = "admin_templates"
)

// Renderer 持有"页面名 -> 已解析模板集合"的映射。
// 在启动时一次性解析完并缓存，请求期间不再解析文件。
type Renderer struct {
	pages map[string]*template.Template
}

// NewRenderer 遍历 templates 目录，为每个页面生成一份"layout + 该页面"的模板集合。
//
// 为什么每个页面单独解析，而不是把所有模板一次 ParseFS 进同一个集合？
// 因为每个页面都会定义 {{define "content"}}，放在同一个集合里会互相覆盖
// （后解析的定义胜出），导致访问 A 页面看到的是 B 页面的内容。
// 分集合解析就天然隔离了。
func NewRenderer(setName string) (*Renderer, error) {
	return newRenderer(templatesDir, setName)
}

// NewAdminRenderer 加载系统管理端（8081）的模板集合。
func NewAdminRenderer() (*Renderer, error) {
	return newRenderer(adminTemplatesDir, "")
}

func newRenderer(dir, setName string) (*Renderer, error) {
	entries, err := fs.ReadDir(assets, dir)
	if err != nil {
		return nil, fmt.Errorf("读取模板目录 %s 失败: %w", dir, err)
	}

	layout := path.Join(dir, layoutFile)
	r := &Renderer{pages: make(map[string]*template.Template, len(entries))}

	// 账套名通过模板函数注入，而不是塞进每个页面的数据结构：
	// 页面结构体有十几个，逐个加字段既啰嗦又容易漏。
	funcs := template.FuncMap{
		"setName": func() string { return setName },
	}

	for _, entry := range entries {
		name := entry.Name()
		// 跳过子目录、非 .html 文件，以及作为骨架的 layout.html 本身。
		if entry.IsDir() || !strings.HasSuffix(name, ".html") || name == layoutFile {
			continue
		}

		tmpl, err := template.New(name).Funcs(funcs).ParseFS(assets, layout, path.Join(dir, name))
		if err != nil {
			// 模板有语法错误时直接让启动失败，而不是等用户点开页面时才 500。
			return nil, fmt.Errorf("解析模板 %s 失败: %w", name, err)
		}
		r.pages[name] = tmpl
	}

	if len(r.pages) == 0 {
		return nil, fmt.Errorf("模板目录 %s 下没有任何页面模板", dir)
	}
	return r, nil
}

// Render 用 layout 作为外壳渲染指定页面。
//
// 用 html/template 而不是 text/template 是安全需要：
// html/template 会按 HTML 上下文自动转义（把 < 变成 &lt;），
// 商品名里就算写了 <script> 也只会被当作文本显示，不会被浏览器执行。
func (r *Renderer) Render(w io.Writer, page string, data any) error {
	tmpl, ok := r.pages[page]
	if !ok {
		// 页面名拼错属于开发期错误，明确报出来比返回空白页好排查。
		return fmt.Errorf("页面模板 %s 未注册", page)
	}
	return tmpl.ExecuteTemplate(w, "layout", data)
}

// StaticFS 返回只包含 static 目录的文件系统，供 http.FileServer 使用。
func StaticFS() (fs.FS, error) {
	return fs.Sub(assets, "static")
}
