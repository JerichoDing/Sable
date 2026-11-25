package chat

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/protocol"
)

const maxAttachmentBytes = 5 * 1024 * 1024
const maxTextAttachmentBytes = 256 * 1024
const maxAttachmentTotal = 20 * 1024 * 1024
const maxAttachments = 8

func imageAttachment(name string, data []byte) (attachment, error) {
	mime := http.DetectContentType(data)
	switch mime {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
	default:
		return attachment{}, fmt.Errorf("不支持的图片格式")
	}
	if len(data) > maxAttachmentBytes {
		return attachment{}, fmt.Errorf("图片不能超过 5 MB")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 24_000_000 {
		return attachment{}, fmt.Errorf("图片损坏或超过 2400 万像素")
	}
	preview, err := ui.DecodeBitmap(data)
	if err != nil {
		return attachment{}, fmt.Errorf("无法解码图片：%w", err)
	}
	return attachment{name: name, size: len(data), preview: preview, image: &protocol.PromptImage{Name: name, MimeType: mime, Data: base64.StdEncoding.EncodeToString(data)}}, nil
}

func readAttachment(path string) (attachment, error) {
	f, err := os.Open(path)
	if err != nil {
		return attachment{}, err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return attachment{}, err
	}
	if !stat.Mode().IsRegular() {
		return attachment{}, fmt.Errorf("请选择文件，不能添加文件夹")
	}
	if stat.Size() > maxAttachmentBytes {
		return attachment{}, fmt.Errorf("文件不能超过 5 MB")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxAttachmentBytes+1))
	if err != nil {
		return attachment{}, err
	}
	if len(data) > maxAttachmentBytes {
		return attachment{}, fmt.Errorf("文件不能超过 5 MB")
	}
	name := filepath.Base(path)
	mime := http.DetectContentType(data)
	if strings.HasPrefix(mime, "image/") {
		return imageAttachment(name, data)
	}
	if len(data) > maxTextAttachmentBytes {
		return attachment{}, fmt.Errorf("文本文件不能超过 256 KB")
	}
	if (!strings.HasPrefix(mime, "text/") && len(data) > 0) || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return attachment{}, fmt.Errorf("支持 UTF-8 文本和 PNG/JPEG/GIF/WebP 图片")
	}
	return attachment{name: name, content: string(data), size: len(data)}, nil
}

func (ch *Chat) acceptAttachments(files []attachment, failures []string) {
	total := 0
	for _, f := range ch.pending {
		total += f.size
	}
	for _, f := range files {
		if len(ch.pending) >= maxAttachments || total+f.size > maxAttachmentTotal {
			failures = append(failures, f.name+"：最多 8 个附件、合计 20 MB")
			continue
		}
		ch.pending = append(ch.pending, f)
		total += f.size
	}
	ch.composer.notice = strings.Join(failures, "\n")
	ch.invalidate()
}

func (ch *Chat) attachFiles(paths []string) {
	if len(paths) == 0 || ch.pilotOpen != "" {
		return
	}
	ch.composer.loading++
	load := func() {
		var files []attachment
		var failures []string
		for i, path := range paths {
			if i >= maxAttachments {
				failures = append(failures, "一次最多添加 8 个附件")
				break
			}
			f, err := readAttachment(path)
			if err != nil {
				failures = append(failures, filepath.Base(path)+"："+err.Error())
			} else {
				files = append(files, f)
			}
		}
		ch.onMain(func() {
			ch.composer.loading--
			if ch.pilotOpen != "" {
				ch.invalidate()
				return
			}
			ch.acceptAttachments(files, failures)
		})
	}
	if ch.win == nil {
		load()
	} else {
		go load()
	}
}

func (ch *Chat) chooseAttachments(imagesOnly bool) {
	if ch.composer.picking {
		return
	}
	ch.composer.picking = true
	opts := mygo.OpenDialogOptions{Parent: ch.win, Title: "添加文件", Multiple: true}
	if imagesOnly {
		opts.Title = "添加图片"
		opts.Filters = []mygo.FileFilter{{Name: "图片", Extensions: []string{"png", "jpg", "jpeg", "gif", "webp"}}}
	}
	go func() {
		paths, err := mygo.Dialog.Open(opts)
		ch.onMain(func() {
			ch.composer.picking = false
			if ch.pilotOpen != "" {
				return
			}
			if err != nil {
				ch.composer.notice = "选择文件失败：" + err.Error()
			} else {
				ch.attachFiles(paths)
			}
			ch.composer.refocus = true
			ch.invalidate()
		})
	}()
}

func replayImages(images []protocol.PromptImage) []attachment {
	var files []attachment
	for i, img := range images {
		if i >= maxAttachments || len(img.Data) > base64.StdEncoding.EncodedLen(maxAttachmentBytes) {
			break
		}
		data, err := base64.StdEncoding.DecodeString(img.Data)
		if err != nil {
			continue
		}
		name := img.Name
		if name == "" {
			name = fmt.Sprintf("图片 %d", i+1)
		}
		f, err := imageAttachment(name, data)
		if err == nil {
			files = append(files, f)
		}
	}
	return files
}
