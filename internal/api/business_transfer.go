package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"meerkit/internal/store"
)

type businessDataCounts = store.BusinessDataCounts

type businessDataChanges struct {
	Incoming businessDataCounts `json:"incoming"`
	Deleted  businessDataCounts `json:"deleted"`
}

func countBusinessData(data *store.BusinessData) *businessDataCounts {
	if data == nil {
		return nil
	}
	return &businessDataCounts{Records: len(data.Records), Deliveries: len(data.Deliveries), Descriptors: len(data.Descriptors)}
}

func extendTransferDeadline(c *gin.Context) {
	controller := http.NewResponseController(c.Writer)
	_ = controller.SetReadDeadline(time.Now().Add(5 * time.Minute))
	_ = controller.SetWriteDeadline(time.Now().Add(10 * time.Minute))
}
