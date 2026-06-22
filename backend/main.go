package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const listenAddr = "127.0.0.1:18176"

const defaultThreshold = 5000.0

var (
	validEventTypes = map[string]bool{
		"temperature":    true,
		"delay":          true,
		"package_damage": true,
		"shortage":       true,
	}
	validStatuses = map[string]bool{
		"pending":        true,
		"pending_review": true,
		"approved":       true,
		"rejected":       true,
		"more_info":      true,
	}
)

type Claim struct {
	ID                 string  `json:"id"`
	ShipmentNo         string  `json:"shipmentNo"`
	StoreName          string  `json:"storeName"`
	ContactName        string  `json:"contactName"`
	EventType          string  `json:"eventType"`
	TemperatureCelsius float64 `json:"temperatureCelsius"`
	RequestedAmount    float64 `json:"requestedAmount"`
	Description        string  `json:"description"`
	Status             string  `json:"status"`
	ApprovedAmount     float64 `json:"approvedAmount"`
	HandlerNote        string  `json:"handlerNote"`
	CreatedAt          string  `json:"createdAt"`
	UpdatedAt          string  `json:"updatedAt"`
}

type OperationRecord struct {
	ID        string `json:"id"`
	ClaimID   string `json:"claimId"`
	Action    string `json:"action"`
	Operator  string `json:"operator"`
	Note      string `json:"note"`
	CreatedAt string `json:"createdAt"`
}

type AppConfig struct {
	Threshold float64 `json:"threshold"`
}

type createClaimRequest struct {
	ShipmentNo         string  `json:"shipmentNo"`
	StoreName          string  `json:"storeName"`
	ContactName        string  `json:"contactName"`
	EventType          string  `json:"eventType"`
	TemperatureCelsius float64 `json:"temperatureCelsius"`
	RequestedAmount    float64 `json:"requestedAmount"`
	Description        string  `json:"description"`
}

type resolveClaimRequest struct {
	Status         string  `json:"status"`
	ApprovedAmount float64 `json:"approvedAmount"`
	HandlerNote    string  `json:"handlerNote"`
}

type reviewRequest struct {
	Action     string `json:"action"`
	RejectNote string `json:"rejectNote"`
}

type updateThresholdRequest struct {
	Threshold float64 `json:"threshold"`
}

type appStore struct {
	mu      sync.RWMutex
	baseDir string

	claims    []Claim
	claimPath string

	records    []OperationRecord
	recordPath string

	config     AppConfig
	configPath string
}

func main() {
	exePath, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	baseDir := filepath.Dir(exePath)
	dataDir := filepath.Join(baseDir, "data")

	store, err := newAppStore(dataDir)
	if err != nil {
		log.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/claims", store.claimsHandler)
	mux.HandleFunc("/api/claims/", store.claimDetailHandler)
	mux.HandleFunc("/api/config/threshold", store.thresholdHandler)

	frontendDir := filepath.Clean(filepath.Join(baseDir, "..", "frontend"))
	mux.Handle("/", http.FileServer(http.Dir(frontendDir)))

	log.Printf("coldchain claim service listening on http://%s", listenAddr)
	log.Fatal(http.ListenAndServe(listenAddr, loggingMiddleware(mux)))
}

func newAppStore(dataDir string) (*appStore, error) {
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return nil, err
	}
	store := &appStore{
		baseDir:    dataDir,
		claimPath:  filepath.Join(dataDir, "claims.json"),
		recordPath: filepath.Join(dataDir, "records.json"),
		configPath: filepath.Join(dataDir, "config.json"),
	}

	if err := store.loadClaims(); err != nil {
		return nil, err
	}
	if err := store.loadRecords(); err != nil {
		return nil, err
	}
	if err := store.loadConfig(); err != nil {
		return nil, err
	}

	return store, nil
}

func (s *appStore) loadClaims() error {
	content, err := os.ReadFile(s.claimPath)
	if errors.Is(err, os.ErrNotExist) || len(strings.TrimSpace(string(content))) == 0 {
		s.claims = seedClaims()
		return s.saveClaims()
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(content, &s.claims)
}

func (s *appStore) loadRecords() error {
	content, err := os.ReadFile(s.recordPath)
	if errors.Is(err, os.ErrNotExist) || len(strings.TrimSpace(string(content))) == 0 {
		s.records = []OperationRecord{}
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(content, &s.records)
}

func (s *appStore) loadConfig() error {
	content, err := os.ReadFile(s.configPath)
	if errors.Is(err, os.ErrNotExist) || len(strings.TrimSpace(string(content))) == 0 {
		s.config = AppConfig{Threshold: defaultThreshold}
		return s.saveConfig()
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(content, &s.config)
}

func (s *appStore) saveClaims() error {
	content, err := json.MarshalIndent(s.claims, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.claimPath, content, 0644)
}

func (s *appStore) saveRecords() error {
	content, err := json.MarshalIndent(s.records, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.recordPath, content, 0644)
}

func (s *appStore) saveConfig() error {
	content, err := json.MarshalIndent(s.config, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.configPath, content, 0644)
}

func (s *appStore) addRecord(claimID, action, operator, note string) {
	now := time.Now().Format(time.RFC3339)
	record := OperationRecord{
		ID:        fmt.Sprintf("OP-%s-%04d", time.Now().Format("20060102"), len(s.records)+1),
		ClaimID:   claimID,
		Action:    action,
		Operator:  operator,
		Note:      note,
		CreatedAt: now,
	}
	s.records = append(s.records, record)
}

func (s *appStore) claimsHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.listClaims(w, r)
	case http.MethodPost:
		s.createClaim(w, r)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *appStore) claimDetailHandler(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/claims/")
	parts := strings.SplitN(path, "/", 2)

	if len(parts) == 2 {
		id := strings.TrimSpace(parts[0])
		sub := parts[1]
		if id == "" {
			writeError(w, http.StatusNotFound, "claim not found")
			return
		}
		switch sub {
		case "review":
			s.reviewClaim(w, r, id)
			return
		case "withdraw":
			s.withdrawClaim(w, r, id)
			return
		case "records":
			s.listRecords(w, r, id)
			return
		}
		writeError(w, http.StatusNotFound, "not found")
		return
	}

	id := strings.TrimSpace(parts[0])
	if id == "" {
		writeError(w, http.StatusNotFound, "claim not found")
		return
	}

	if r.Method == http.MethodPatch {
		s.resolveClaim(w, r, id)
		return
	}

	writeError(w, http.StatusMethodNotAllowed, "method not allowed")
}

func (s *appStore) listClaims(w http.ResponseWriter, r *http.Request) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	eventType := strings.TrimSpace(r.URL.Query().Get("eventType"))
	if status != "" && !validStatuses[status] {
		writeError(w, http.StatusBadRequest, "invalid status")
		return
	}
	if eventType != "" && !validEventTypes[eventType] {
		writeError(w, http.StatusBadRequest, "invalid event type")
		return
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	var result []Claim
	for _, claim := range s.claims {
		if status != "" && claim.Status != status {
			continue
		}
		if eventType != "" && claim.EventType != eventType {
			continue
		}
		result = append(result, claim)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].CreatedAt > result[j].CreatedAt
	})
	writeJSON(w, http.StatusOK, result)
}

func (s *appStore) createClaim(w http.ResponseWriter, r *http.Request) {
	var req createClaimRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	req.ShipmentNo = strings.TrimSpace(req.ShipmentNo)
	req.StoreName = strings.TrimSpace(req.StoreName)
	req.ContactName = strings.TrimSpace(req.ContactName)
	req.EventType = normalizeKey(req.EventType)
	req.Description = strings.TrimSpace(req.Description)
	if err := validateCreateRequest(req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, claim := range s.claims {
		if strings.EqualFold(claim.ShipmentNo, req.ShipmentNo) {
			writeError(w, http.StatusConflict, "shipment claim already exists")
			return
		}
	}
	now := time.Now().Format(time.RFC3339)
	claim := Claim{
		ID:                 nextClaimID(now, len(s.claims)+1),
		ShipmentNo:         req.ShipmentNo,
		StoreName:          req.StoreName,
		ContactName:        req.ContactName,
		EventType:          req.EventType,
		TemperatureCelsius: req.TemperatureCelsius,
		RequestedAmount:    req.RequestedAmount,
		Description:        req.Description,
		Status:             "pending",
		ApprovedAmount:     0,
		HandlerNote:        "",
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	s.claims = append(s.claims, claim)
	s.addRecord(claim.ID, "create", "system", "赔付申请已创建")
	if err := s.saveClaims(); err != nil {
		writeError(w, http.StatusInternalServerError, "save claim failed")
		return
	}
	_ = s.saveRecords()
	writeJSON(w, http.StatusCreated, claim)
}

func (s *appStore) resolveClaim(w http.ResponseWriter, r *http.Request, id string) {
	var req resolveClaimRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	req.Status = normalizeKey(req.Status)
	req.HandlerNote = strings.TrimSpace(req.HandlerNote)
	if err := validateResolveRequest(req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.claims {
		if s.claims[i].ID != id {
			continue
		}
		if s.claims[i].Status != "pending" {
			writeError(w, http.StatusBadRequest, "only pending claims can be resolved")
			return
		}

		finalStatus := req.Status
		actionNote := ""

		if req.Status == "approved" && req.ApprovedAmount >= s.config.Threshold {
			finalStatus = "pending_review"
			actionNote = fmt.Sprintf("一审通过，赔付金额 %.2f 达到阈值 %.2f，进入待二审", req.ApprovedAmount, s.config.Threshold)
		} else if req.Status == "approved" {
			actionNote = fmt.Sprintf("一审通过，赔付金额 %.2f 低于阈值 %.2f，直接生效", req.ApprovedAmount, s.config.Threshold)
		} else if req.Status == "rejected" {
			actionNote = "一审驳回"
		} else {
			actionNote = "一审要求补充资料"
		}

		s.claims[i].Status = finalStatus
		s.claims[i].ApprovedAmount = req.ApprovedAmount
		s.claims[i].HandlerNote = req.HandlerNote
		s.claims[i].UpdatedAt = time.Now().Format(time.RFC3339)
		s.addRecord(id, "resolve_first", "handler", actionNote)

		if err := s.saveClaims(); err != nil {
			writeError(w, http.StatusInternalServerError, "save claim failed")
			return
		}
		_ = s.saveRecords()
		writeJSON(w, http.StatusOK, s.claims[i])
		return
	}
	writeError(w, http.StatusNotFound, "claim not found")
}

func (s *appStore) reviewClaim(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPatch {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req reviewRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	req.Action = normalizeKey(req.Action)
	req.RejectNote = strings.TrimSpace(req.RejectNote)

	if req.Action != "approve" && req.Action != "reject" {
		writeError(w, http.StatusBadRequest, "action must be approve or reject")
		return
	}
	if req.Action == "reject" && req.RejectNote == "" {
		writeError(w, http.StatusBadRequest, "reject note is required when rejecting")
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.claims {
		if s.claims[i].ID != id {
			continue
		}
		if s.claims[i].Status != "pending_review" {
			writeError(w, http.StatusBadRequest, "only pending_review claims can be reviewed")
			return
		}

		now := time.Now().Format(time.RFC3339)
		if req.Action == "approve" {
			s.claims[i].Status = "approved"
			s.claims[i].UpdatedAt = now
			s.addRecord(id, "review_approve", "reviewer", "二审确认通过")
		} else {
			s.claims[i].Status = "rejected"
			s.claims[i].UpdatedAt = now
			s.addRecord(id, "review_reject", "reviewer", fmt.Sprintf("二审否决: %s", req.RejectNote))
		}

		if err := s.saveClaims(); err != nil {
			writeError(w, http.StatusInternalServerError, "save claim failed")
			return
		}
		_ = s.saveRecords()
		writeJSON(w, http.StatusOK, s.claims[i])
		return
	}
	writeError(w, http.StatusNotFound, "claim not found")
}

func (s *appStore) withdrawClaim(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.claims {
		if s.claims[i].ID != id {
			continue
		}
		if s.claims[i].Status != "pending_review" {
			writeError(w, http.StatusBadRequest, "only pending_review claims can be withdrawn")
			return
		}

		s.claims[i].Status = "pending"
		s.claims[i].ApprovedAmount = 0
		s.claims[i].HandlerNote = ""
		s.claims[i].UpdatedAt = time.Now().Format(time.RFC3339)
		s.addRecord(id, "withdraw", "handler", "一审处理人撤回，二审队列同步移除")

		if err := s.saveClaims(); err != nil {
			writeError(w, http.StatusInternalServerError, "save claim failed")
			return
		}
		_ = s.saveRecords()
		writeJSON(w, http.StatusOK, s.claims[i])
		return
	}
	writeError(w, http.StatusNotFound, "claim not found")
}

func (s *appStore) listRecords(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	var result []OperationRecord
	for _, rec := range s.records {
		if rec.ClaimID == id {
			result = append(result, rec)
		}
	}
	if result == nil {
		result = []OperationRecord{}
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *appStore) thresholdHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.mu.RLock()
		defer s.mu.RUnlock()
		writeJSON(w, http.StatusOK, s.config)

	case http.MethodPut:
		var req updateThresholdRequest
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeError(w, http.StatusBadRequest, "read body failed")
			return
		}
		if err := json.Unmarshal(body, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid json body")
			return
		}
		if req.Threshold <= 0 {
			writeError(w, http.StatusBadRequest, "threshold must be greater than 0")
			return
		}

		s.mu.Lock()
		defer s.mu.Unlock()
		s.config.Threshold = req.Threshold
		if err := s.saveConfig(); err != nil {
			writeError(w, http.StatusInternalServerError, "save config failed")
			return
		}
		writeJSON(w, http.StatusOK, s.config)

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func validateCreateRequest(req createClaimRequest) error {
	if len(req.ShipmentNo) < 4 || len(req.ShipmentNo) > 40 {
		return errors.New("shipment number must be 4 to 40 characters")
	}
	if req.StoreName == "" || len(req.StoreName) > 80 {
		return errors.New("store name is required and must be within 80 characters")
	}
	if req.ContactName == "" || len(req.ContactName) > 40 {
		return errors.New("contact name is required and must be within 40 characters")
	}
	if !validEventTypes[req.EventType] {
		return errors.New("invalid event type")
	}
	if req.TemperatureCelsius < -40 || req.TemperatureCelsius > 40 {
		return errors.New("temperature must be between -40 and 40")
	}
	if req.RequestedAmount <= 0 || req.RequestedAmount > 100000 {
		return errors.New("requested amount must be between 0 and 100000")
	}
	if len(req.Description) < 8 || len(req.Description) > 500 {
		return errors.New("description must be 8 to 500 characters")
	}
	return nil
}

func validateResolveRequest(req resolveClaimRequest) error {
	if !validStatuses[req.Status] || req.Status == "pending" || req.Status == "pending_review" {
		return errors.New("status must be approved, rejected, or more_info")
	}
	if req.HandlerNote == "" || len(req.HandlerNote) > 300 {
		return errors.New("handler note is required and must be within 300 characters")
	}
	if req.Status == "approved" {
		if req.ApprovedAmount <= 0 || req.ApprovedAmount > 100000 {
			return errors.New("approved amount must be between 0 and 100000")
		}
		return nil
	}
	if req.ApprovedAmount != 0 {
		return errors.New("approved amount must be 0 unless approved")
	}
	return nil
}

func seedClaims() []Claim {
	now := time.Now().Add(-2 * time.Hour).Format(time.RFC3339)
	return []Claim{
		{
			ID:                 "CLM-" + time.Now().Format("20060102") + "-0001",
			ShipmentNo:         "SHIP-DEMO-001",
			StoreName:          "Demo Store",
			ContactName:        "Demo Contact",
			EventType:          "temperature",
			TemperatureCelsius: 9.8,
			RequestedAmount:    860,
			Description:        "Frozen goods arrived above agreed temperature for 42 minutes.",
			Status:             "pending",
			ApprovedAmount:     0,
			HandlerNote:        "",
			CreatedAt:          now,
			UpdatedAt:          now,
		},
	}
}

func nextClaimID(now string, seq int) string {
	parsed, err := time.Parse(time.RFC3339, now)
	if err != nil {
		parsed = time.Now()
	}
	return fmt.Sprintf("CLM-%s-%04d", parsed.Format("20060102"), seq)
}

func normalizeKey(value string) string {
	return strings.TrimSpace(strings.ToLower(value))
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf("%s %s", r.Method, r.URL.String())
		next.ServeHTTP(w, r)
	})
}
