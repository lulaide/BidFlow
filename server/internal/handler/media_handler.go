package handler

import (
	"errors"
	"net/http"

	"bidflow/internal/model"
	"bidflow/internal/service"
	"github.com/gin-gonic/gin"
)

const maxMultipartBodyBytes = service.MaxAuctionImageBytes + (1 << 20)

type MediaHandler struct {
	media *service.MediaService
}

func NewMediaHandler(media *service.MediaService) *MediaHandler {
	return &MediaHandler{media: media}
}

func (h *MediaHandler) Upload(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxMultipartBodyBytes)

	if err := c.Request.ParseMultipartForm(service.MaxAuctionImageBytes); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(c, model.ErrFileTooLarge)
			return
		}
		writeError(c, model.ErrInvalidInput)
		return
	}

	purpose := model.MediaPurpose(c.PostForm("purpose"))
	fileHeader, err := c.FormFile("file")
	if err != nil {
		writeError(c, model.ErrInvalidInput)
		return
	}

	file, err := fileHeader.Open()
	if err != nil {
		writeError(c, model.ErrInvalidInput)
		return
	}
	defer file.Close()

	res, err := h.media.Upload(c.Request.Context(), currentUserID(c), purpose, file)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"media": res})
}
