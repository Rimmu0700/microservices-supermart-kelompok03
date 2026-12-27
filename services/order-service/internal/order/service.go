package order

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/nusantara-supermart/backend/internal/messaging"
	"github.com/nusantara-supermart/backend/pkg/telemetry"
)

type Service interface {
	GetCart(customerID string) (*Cart, error)
	AddToCart(ctx context.Context, customerID string, req AddToCartRequest) error
	UpdateCartItem(itemID string, req UpdateCartItemRequest) error
	RemoveCartItem(itemID string) error
	Checkout(ctx context.Context, customerID string, req CheckoutRequest) (*Order, error)
	GetOrders(customerID, userRole, statusID string) ([]Order, error)
	GetOrderByID(id string) (*Order, []OrderItem, *OrderShippingDetail, []OrderStatusHistory, []OrderNote, error)
	UpdateStatus(orderID, statusCode, notes string) error
	CancelOrder(orderID, reason, userID string) error
	AddOrderNote(orderID, userID, content string) error
	GetStatuses() ([]OrderStatus, error)
}

// CatalogClient adalah kontrak Order -> Catalog (implementasi: gRPC, lihat catalog_client.go).
type CatalogClient interface {
	GetProduct(ctx context.Context, productID string) (*ProductInfo, error)
}

// StockClient adalah kontrak Order -> Inventory untuk melepas reservasi stok (implementasi: HTTP internal).
type StockClient interface {
	ReleaseStock(orderID string) error
}

type orderService struct {
	repo    Repository
	catalog CatalogClient
	stock   StockClient
}

func NewService(repo Repository, catalog CatalogClient, stock StockClient) Service {
	return &orderService{
		repo:    repo,
		catalog: catalog,
		stock:   stock,
	}
}

func (s *orderService) GetCart(customerID string) (*Cart, error) {
	cart, err := s.repo.GetOrCreateCart(customerID)
	if err != nil {
		return nil, err
	}
	items, err := s.repo.GetCartItems(cart.ID)
	if err != nil {
		return nil, err
	}
	cart.Items = items
	return cart, nil
}

func (s *orderService) AddToCart(ctx context.Context, customerID string, req AddToCartRequest) (err error) {
	ctx, span := telemetry.Start(ctx, "order.add_to_cart")
	defer func() {
		if err != nil {
			telemetry.Fail(span, err)
		}
		span.End()
	}()

	if req.Quantity <= 0 {
		return errors.New("quantity must be greater than zero")
	}

	// Order -> Catalog lewat gRPC: pastikan produk ada
	prod, err := s.catalog.GetProduct(ctx, req.ProductID)
	if errors.Is(err, ErrProductNotFound) {
		return errors.New("product does not exist")
	}
	if err != nil {
		return fmt.Errorf("catalog service unavailable: %w", err)
	}
	if prod == nil {
		return errors.New("product does not exist")
	}

	cart, err := s.repo.GetOrCreateCart(customerID)
	if err != nil {
		return err
	}

	return s.repo.AddToCart(cart.ID, req.ProductID, req.Quantity)
}

func (s *orderService) UpdateCartItem(itemID string, req UpdateCartItemRequest) error {
	return s.repo.UpdateCartItem(itemID, req.Quantity)
}

func (s *orderService) RemoveCartItem(itemID string) error {
	return s.repo.RemoveCartItem(itemID)
}

// warehouseRegion mencari kota gudang untuk dipakai sebagai segmen wilayah pada routing key.
func (s *orderService) warehouseRegion(warehouseID string) string {
	city, err := s.repo.GetWarehouseCity(warehouseID) // dari tabel replika warehouses
	if err == nil {
		if slug := messaging.Slug(city); slug != "" {
			return slug
		}
	}
	return "unknown"
}

// newTrackingNumber membentuk nomor resi sesuai kurir (aturan yang dulu ada di repository).
func newTrackingNumber(courierName string) string {
	now := time.Now()
	prefix := "GOSEND"
	c := strings.ToLower(courierName)
	if strings.Contains(c, "jne") {
		prefix = "JNE"
	} else if strings.Contains(c, "internal") || strings.Contains(c, "express") || strings.Contains(c, "nusantara") {
		prefix = "EXP"
	}
	return fmt.Sprintf("%s-%s-%04d", prefix, now.Format("20060102"), now.Unix()%10000)
}

func (s *orderService) Checkout(ctx context.Context, customerID string, req CheckoutRequest) (res *Order, err error) {
	ctx, span := telemetry.Start(ctx, "order.checkout")
	defer func() {
		if err != nil {
			telemetry.Fail(span, err)
		}
		span.End()
	}()

	cart, err := s.GetCart(customerID)
	if err != nil || len(cart.Items) == 0 {
		return nil, errors.New("cart is empty")
	}

	if req.ShippingAddressID == "" || req.WarehouseID == "" {
		return nil, errors.New("shipping_address_id and warehouse_id are required")
	}

	awaitingStatus, err := s.repo.GetOrderStatusByCode("AWAITING_PAYMENT")
	if err != nil {
		return nil, fmt.Errorf("order status AWAITING_PAYMENT not found: %w", err)
	}

	// Calculate totals
	var grossTotal float64
	orderItems := make([]OrderItem, len(cart.Items))
	for i, item := range cart.Items {
		grossTotal += item.Subtotal
		orderItems[i] = OrderItem{
			ProductID: item.ProductID,
			Quantity:  item.Quantity,
			UnitPrice: item.ProductPrice,
			Subtotal:  item.Subtotal,
		}
	}

	discountAmount := 0.00
	if req.VoucherCode != "" {
		discountAmount = 20000.00 // Standard voucher discount
		if discountAmount > grossTotal {
			discountAmount = grossTotal
		}
	}

	taxAmount := (grossTotal - discountAmount) * 0.11 // PPN 11%
	shippingFee := 15000.00                           // Fixed estimate
	totalNet := (grossTotal - discountAmount) + taxAmount + shippingFee

	orderNumber := fmt.Sprintf("ORD-%s-%04d", time.Now().Format("20060102"), time.Now().Unix()%10000)
	orderID := uuid.NewString()

	newOrder := &Order{
		ID:                orderID,
		OrderNumber:       orderNumber,
		CustomerID:        customerID,
		ShippingAddressID: req.ShippingAddressID,
		OrderStatusID:     awaitingStatus.ID,
		WarehouseID:       req.WarehouseID,
		TotalGrossAmount:  grossTotal,
		DiscountAmount:    discountAmount,
		TaxAmount:         taxAmount,
		ShippingFee:       shippingFee,
		TotalNetAmount:    totalNet,
	}

	courierName := req.CourierName
	if courierName == "" {
		courierName = "GoSend Instant Fulfillment"
	}
	trackingNumber := newTrackingNumber(courierName)
	shipping := &OrderShippingDetail{
		OrderID:        orderID,
		CourierName:    courierName,
		TrackingNumber: &trackingNumber,
		ShippingCost:   shippingFee,
	}

	// ===== PERUBAHAN TUGAS 3 =====
	// SEBELUM: for tiap item -> inventorySvc.ReserveStock(...)  (sinkron, tight temporal coupling)
	// SEKARANG: Order hanya menyimpan pesanan + event OrderPlaced dalam SATU transaksi (outbox).
	//           Reservasi stok dilakukan Inventory secara asinkron lewat RabbitMQ.
	region := s.warehouseRegion(req.WarehouseID)

	eventItems := make([]messaging.OrderItemData, len(orderItems))
	for i, it := range orderItems {
		eventItems[i] = messaging.OrderItemData{ProductID: it.ProductID, Quantity: it.Quantity}
	}
	ev, err := messaging.NewEvent(messaging.EventOrderPlaced, "order-service", messaging.OrderPlacedData{
		OrderID:        orderID,
		OrderNumber:    orderNumber,
		CustomerID:     customerID,
		WarehouseID:    req.WarehouseID,
		Region:         region,
		TotalNetAmount: int64(math.Round(totalNet)),
		Currency:       "IDR",
		Items:          eventItems,
		TotalNetExact:  totalNet,
		CourierName:    courierName,
		TrackingNumber: trackingNumber,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to build OrderPlaced event: %w", err)
	}
	payload, err := json.Marshal(ev)
	if err != nil {
		return nil, fmt.Errorf("failed to encode OrderPlaced event: %w", err)
	}
	outbox := &messaging.OutboxMessage{
		ID:            ev.EventID,
		AggregateType: "order",
		AggregateID:   orderID,
		EventType:     ev.EventType,
		RoutingKey:    fmt.Sprintf("order.%s.placed", region), // <domain>.<wilayah>.<status>
		Payload:       payload,
	}

	// Save order + outbox event (atomik) - custom span "db.create_order" (SLOW_DB_MS = simulasi lambat)
	dbCtx, dbSpan := telemetry.Start(ctx, "db.create_order")
	telemetry.SimulateDelay("SLOW_DB_MS")
	dbErr := s.repo.CreateOrder(newOrder, orderItems, shipping, outbox)
	if dbErr != nil {
		telemetry.Fail(dbSpan, dbErr)
	}
	dbSpan.End()
	if dbErr != nil {
		return nil, fmt.Errorf("failed to create order: %w", dbErr)
	}
	slog.InfoContext(dbCtx, "order_created", "order_number", orderNumber, "items", len(orderItems))

	// Clear cart
	_ = s.repo.ClearCart(cart.ID)

	return newOrder, nil
}

func (s *orderService) GetOrders(customerID, userRole, statusID string) ([]Order, error) {
	// If customer, only see own orders
	if userRole == "CUSTOMER" {
		return s.repo.GetOrders(customerID, statusID)
	}
	// Staff/Admin sees all
	return s.repo.GetOrders("", statusID)
}

func (s *orderService) GetOrderByID(id string) (*Order, []OrderItem, *OrderShippingDetail, []OrderStatusHistory, []OrderNote, error) {
	order, err := s.repo.GetOrderByID(id)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	items, _ := s.repo.GetOrderItems(id)
	shipping, _ := s.repo.GetOrderShippingDetail(id)
	histories, _ := s.repo.GetOrderStatusHistories(id)
	notes, _ := s.repo.GetOrderNotes(id)

	return order, items, shipping, histories, notes, nil
}

func (s *orderService) UpdateStatus(orderID, statusCode, notes string) error {
	status, err := s.repo.GetOrderStatusByCode(statusCode)
	if err != nil {
		return fmt.Errorf("status code %s not found", statusCode)
	}
	return s.repo.UpdateOrderStatus(orderID, status.ID, notes)
}

func (s *orderService) CancelOrder(orderID, reason, userID string) error {
	cancelledStatus, err := s.repo.GetOrderStatusByCode("CANCELLED")
	if err != nil {
		return err
	}

	// Order -> Inventory (HTTP internal): lepas stok yang direservasi. Best-effort seperti sebelumnya.
	_ = s.stock.ReleaseStock(orderID)

	return s.repo.CancelOrder(orderID, reason, userID, cancelledStatus.ID)
}

func (s *orderService) AddOrderNote(orderID, userID, content string) error {
	note := &OrderNote{
		OrderID:      orderID,
		AuthorUserID: userID,
		NoteContent:  content,
	}
	return s.repo.AddOrderNote(note)
}

func (s *orderService) GetStatuses() ([]OrderStatus, error) {
	return s.repo.GetOrderStatuses()
}
