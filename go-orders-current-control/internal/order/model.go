package order

import "time"

type Status string

const (
	StatusNew        Status = "new"
	StatusProcessing Status = "processing"
	StatusCompleted  Status = "completed"
	StatusCancelled  Status = "cancelled"
)

type Item struct {
	Name     string `json:"name" minLength:"1" binding:"required" example:"Keyboard"`
	Quantity int    `json:"quantity" minimum:"1" binding:"required" example:"1"`
	Price    int64  `json:"price" minimum:"1" binding:"required" example:"500000"`
}

type StatusChange struct {
	Status    Status    `json:"status" enums:"new,processing,completed,cancelled"`
	ChangedAt time.Time `json:"changed_at"`
}

type Order struct {
	ID         int64          `json:"id"`
	Items      []Item         `json:"items" minItems:"1" binding:"required"`
	TotalPrice int64          `json:"total_price"`
	Status     Status         `json:"status" enums:"new,processing,completed,cancelled"`
	CreatedAt  time.Time      `json:"created_at"`
	History    []StatusChange `json:"-"`
}

type CreateOrderInput struct {
	Items []Item `json:"items" minItems:"1" binding:"required"`
}

type UpdateStatusInput struct {
	Status Status `json:"status" binding:"required" enums:"new,processing,completed,cancelled" example:"processing"`
}
