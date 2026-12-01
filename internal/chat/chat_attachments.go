package chat

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"sable/internal/protocol"
	"sable/internal/theme"
)

const (
	maxAttachments         = 8
	maxAttachmentBytes     = 2 << 20
	maxTextAttachmentBytes = 256 << 10
	maxAttachmentTotal     = 2 << 20
	// Paged history drops images from a row over 4 MiB. Leave 1 MiB for
	// the typed prompt and event envelope, accounting for base64 and JSON escaping.
	maxAttachmentWireBytes = 3 << 20
	maxAttachmentPixels    = 24_000_000
	// Existing Pi records can contain the whole range accepted by the
	// sidecar, even when they would be too large for a new paged-history row.
	maxReplayImageBytes = 5 << 20
	maxReplayImageTotal = 20 << 20
)

var (
	errAttachmentCount = errors.New("最多添加 8 个附件")
	errAttachmentTotal = errors.New("附件合计不能超过 2 MiB")
	errAttachmentWire  = errors.New("附件编码后合计不能超过 3 MiB")
	errAttachmentSize  = errors.New("单个文件不能超过 2 MiB")
	errTextSize        = errors.New("文本文件不能超过 256 KiB")
)

type attachmentBudget struct{ slots, raw, wire int }

func remainingAttachmentBudget(files []attachment) attachmentBudget {
	b := attachmentBudget{maxAttachments, maxAttachmentTotal, maxAttachmentWireBytes}
	for _, f := range files {
		b.consume(f)
	}
	return b
}

func (b *attachmentBudget) consume(f attachment) {
	b.slots--
	b.raw -= f.size
	b.wire -= f.wireBytes
}

func (b attachmentBudget) check(size int64, wire int) error {
	switch {
	case b.slots <= 0:
		return errAttachmentCount
	case size > maxAttachmentBytes:
		return errAttachmentSize
	case size > int64(b.raw):
		return errAttachmentTotal
	case wire > b.wire:
		return errAttachmentWire
	}
	return nil
}

func (ch *Chat) pendingAttachmentBytes() int {
	return maxAttachmentTotal - remainingAttachmentBudget(ch.pending).raw
}

func imageAttachment(name string, data []byte) (attachment, error) {
	return remainingAttachmentBudget(nil).image(name, data)
}

func (b attachmentBudget) image(name string, data []byte) (attachment, error) {
	if err := b.check(int64(len(data)), 0); err != nil {
		return attachment{}, err
	}
	return decodeAttachmentImage(name, data, "", b.wire)
}

func decodeAttachmentImage(name string, data []byte, encoded string, wireLimit int) (attachment, error) {
	mime := http.DetectContentType(data)
	switch mime {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
	default:
		return attachment{}, fmt.Errorf("不支持的图片格式")
	}
	img := &protocol.PromptImage{Name: name, MimeType: mime}
	metadata, _ := json.Marshal(img)
	wire := len(metadata) + base64.StdEncoding.EncodedLen(len(data)) + 1 // array separator
	if wire > wireLimit {
		return attachment{}, errAttachmentWire
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxAttachmentPixels/cfg.Height {
		return attachment{}, fmt.Errorf("图片损坏或超过 2400 万像素")
	}
	// The largest attachment chip is 48 logical pixels. Retain a Retina
	// thumbnail while the original compressed bytes travel to the model.
	preview, err := ui.DecodeBitmapScaled(data, int(2*theme.ComposerThumbnailSize))
	if err != nil {
		return attachment{}, fmt.Errorf("无法解码图片：%w", err)
	}
	if encoded == "" {
		encoded = base64.StdEncoding.EncodeToString(data)
	}
	img.Data = encoded
	return attachment{name: name, size: len(data), wireBytes: wire, preview: preview, image: img}, nil
}

func readAttachment(path string) (attachment, error) {
	return remainingAttachmentBudget(nil).read(path)
}

func (b attachmentBudget) read(path string) (attachment, error) {
	// A path can point to a FIFO (or be replaced with one). Do not wait for
	// a writer before checking the mode of the file we actually opened.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return attachment{}, err
	}
	defer f.Close()
	return b.readOpen(f, filepath.Base(path))
}

func (b attachmentBudget) readOpen(f *os.File, name string) (attachment, error) {
	info, err := f.Stat()
	if err != nil {
		return attachment{}, err
	}
	if !info.Mode().IsRegular() {
		return attachment{}, errors.New("请选择普通文件")
	}
	if err := b.check(info.Size(), 0); err != nil {
		return attachment{}, err
	}
	// Detect the type before reading the body. A large text file gets the
	// lower text limit even when its extension is an image extension.
	r := bufio.NewReaderSize(f, 512)
	prefix, err := r.Peek(512)
	if err != nil && err != io.EOF {
		return attachment{}, err
	}
	mime := http.DetectContentType(prefix)
	isImage := strings.HasPrefix(mime, "image/")
	limit := min(maxAttachmentBytes, b.raw)
	if !isImage {
		if info.Size() > maxTextAttachmentBytes {
			return attachment{}, errTextSize
		}
		if len(prefix) > 0 && !strings.HasPrefix(mime, "text/") {
			return attachment{}, errors.New("支持 UTF-8 文本和 PNG/JPEG/GIF/WebP 图片")
		}
		limit = min(limit, maxTextAttachmentBytes)
	}
	data, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return attachment{}, err
	}
	if err := b.check(int64(len(data)), 0); err != nil {
		return attachment{}, err
	}
	if isImage {
		return b.image(name, data)
	}
	if len(data) > maxTextAttachmentBytes {
		return attachment{}, errTextSize
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return attachment{}, errors.New("支持 UTF-8 文本和 PNG/JPEG/GIF/WebP 图片")
	}
	file := textAttachment(name, string(data))
	return file, b.check(int64(file.size), file.wireBytes)
}

func textAttachment(name, content string) attachment {
	file := attachment{name: name, content: content, size: len(content)}
	text, _ := buildPromptPayload("", []attachment{file})
	encoded, _ := json.Marshal(text)
	file.wireBytes = len(encoded) - 2 // the shared prompt string owns the quotes
	return file
}

func (ch *Chat) acceptAttachments(files []attachment, failures []string) {
	b := remainingAttachmentBudget(ch.pending)
	for _, f := range files {
		if err := b.check(int64(f.size), f.wireBytes); err != nil {
			failures = append(failures, err.Error()+"："+f.name)
			continue
		}
		ch.pending = append(ch.pending, f)
		b.consume(f)
	}
	ch.composer.notice = strings.Join(failures, "\n")
	ch.invalidate()
}

func (ch *Chat) attachmentIntakeReady() bool {
	var err error
	switch {
	case ch.composer.loading != 0 || ch.composer.picking:
		err = errors.New("已有附件读取中，本次未添加")
	case len(ch.pending) >= maxAttachments:
		err = errAttachmentCount
	case ch.pendingAttachmentBytes() >= maxAttachmentTotal:
		err = errAttachmentTotal
	default:
		return true
	}
	ch.composer.notice = err.Error()
	ch.invalidate()
	return false
}

func (ch *Chat) loadAttachments(count int, load func(int, attachmentBudget) (attachment, string, error)) {
	if !ch.attachmentIntakeReady() {
		return
	}
	b := remainingAttachmentBudget(ch.pending)
	ch.composer.loading++
	ch.composer.notice = ""
	ch.launchUIWork(func() {
		var files []attachment
		var failures []string
		for i := range count {
			if i >= maxAttachments || b.slots == 0 {
				failures = append(failures, errAttachmentCount.Error())
				break
			}
			if b.raw == 0 {
				failures = append(failures, errAttachmentTotal.Error())
				break
			}
			f, name, err := load(i, b)
			if err != nil {
				// os.PathError prefixes the full path; show the cause first and
				// the basename just once so a long name cannot bury the reason.
				var pe *os.PathError
				if errors.As(err, &pe) {
					err = pe.Err
				}
				failures = append(failures, err.Error()+"："+name)
				continue
			}
			b.consume(f)
			files = append(files, f)
		}
		ch.onMain(func() {
			ch.composer.loading--
			// Do not erase an overlapping drop/paste rejection when this batch finishes.
			if ch.composer.notice != "" {
				failures = append(failures, ch.composer.notice)
			}
			ch.acceptAttachments(files, failures)
		})
	})
}

func (ch *Chat) attachFiles(paths []string) { ch.attachPaths(paths, false) }

func (ch *Chat) attachPaths(paths []string, imagesOnly bool) {
	if len(paths) == 0 {
		return
	}
	count := len(paths)
	// MyGo owns the dropped path slice; take only the entries our worker can read.
	paths = slices.Clone(paths[:min(count, maxAttachments)])
	ch.loadAttachments(count, func(i int, b attachmentBudget) (attachment, string, error) {
		f, err := b.read(paths[i])
		if imagesOnly && err == nil && f.image == nil {
			err = errors.New("请选择 PNG、JPEG、GIF 或 WebP 图片")
		}
		return f, filepath.Base(paths[i]), err
	})
}

func (ch *Chat) chooseAttachments(imagesOnly bool) {
	if !ch.attachmentIntakeReady() {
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
			ch.finishAttachmentSelection(paths, err, imagesOnly)
		})
	}()
}

func (ch *Chat) finishAttachmentSelection(paths []string, err error, imagesOnly bool) {
	ch.composer.picking = false
	if err != nil {
		ch.composer.notice = "选择文件失败：" + err.Error()
	} else {
		ch.attachPaths(paths, imagesOnly)
	}
	if ch.manager == nil || ch.manager.visible[ch] {
		ch.composer.refocus = true
	}
	ch.invalidate()
}

func replayImages(images []protocol.PromptImage) []attachment {
	return replayImagesWithPresentation(images, nil)
}

func replayImagesWithPresentation(images []protocol.PromptImage, p *protocol.MessagePresentation) []attachment {
	var files []attachment
	remaining := maxReplayImageTotal
	for i, img := range images[:min(len(images), maxAttachments)] {
		limit := min(remaining, maxReplayImageBytes)
		if len(img.Data) > base64.StdEncoding.EncodedLen(limit) || strings.ContainsAny(img.Data, "\r\n") {
			continue
		}
		data, err := base64.StdEncoding.Strict().DecodeString(img.Data)
		if err != nil || len(data) > limit {
			continue
		}
		name := img.Name
		if name == "" {
			name = fmt.Sprintf("图片 %d", i+1)
		}
		f, err := decodeAttachmentImage(name, data, img.Data, math.MaxInt)
		if err == nil {
			if p != nil && i < len(p.ImageWorkspace) && p.ImageWorkspace[i] && i < len(p.ImageNames) && p.ImageNames[i] == name {
				f.workspacePath = name
			}
			files = append(files, f)
			remaining -= f.size
		}
	}
	return files
}
