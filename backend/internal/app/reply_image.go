package app

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
)

const maxReplyImage = 5 << 20

type replyImage struct {
	plan *materialPlan
}

// Text-only clients can keep using JSON. Multipart requests carry ordered materials via files/materials.
func bindReplyImage(c *gin.Context, dst any) (replyImage, error) {
	var img replyImage
	if c.ContentType() != "multipart/form-data" {
		return img, c.ShouldBindJSON(dst)
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxMaterialTotal+(1<<20))
	if err := c.Request.ParseMultipartForm(maxReplyImage); err != nil {
		return img, errors.New("表单无效或素材总计超过 64 MiB")
	}
	form := c.Request.MultipartForm
	defer form.RemoveAll()
	if err := c.ShouldBind(dst); err != nil {
		return img, errors.New("表单字段无效")
	}
	if form.File["files"] != nil || form.Value["materials"] != nil {
		if len(form.File) > 1 || (len(form.File) == 1 && form.File["files"] == nil) {
			return img, errors.New("请使用 files 上传素材")
		}
		p, err := readMaterialPlan(form)
		return replyImage{plan: p}, err
	}
	if len(form.File) > 0 {
		return img, errors.New("请使用 files 上传素材")
	}
	return img, nil
}
