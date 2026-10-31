package httpapi

import (
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	pushsender "github.com/pulse/pulse-server/internal/push"
	"github.com/pulse/pulse-server/internal/security"
)

func getVapidPublicKey(w http.ResponseWriter, r *http.Request, publicKey string) {
	writeJSON(w, 200, map[string]any{"data": map[string]string{"public_key": publicKey}})
}
func listPushSubscriptions(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query(r.Context(), `SELECT id,device_id,endpoint,expiration_time,created_at FROM push_subscriptions WHERE disabled_at IS NULL ORDER BY created_at DESC`)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to list subscriptions")
		return
	}
	defer rows.Close()
	items := []pushRecord{}
	for rows.Next() {
		var x pushRecord
		if err := rows.Scan(&x.ID, &x.DeviceID, &x.Endpoint, &x.ExpirationTime, &x.CreatedAt); err != nil {
			writeError(w, r, 500, "internal_error", "Unable to list subscriptions")
			return
		}
		items = append(items, x)
	}
	writeJSON(w, 200, map[string]any{"data": items})
}
func upsertPushSubscription(db *pgxpool.Pool, encryptionKey string, w http.ResponseWriter, r *http.Request) {
	var req struct {
		DeviceID     uuid.UUID `json:"device_id"`
		Subscription struct {
			Endpoint       string `json:"endpoint"`
			ExpirationTime *int64 `json:"expirationTime"`
			Keys           struct {
				P256DH string `json:"p256dh"`
				Auth   string `json:"auth"`
			} `json:"keys"`
		} `json:"subscription"`
	}
	if decodeJSON(r, &req) != nil || req.DeviceID == uuid.Nil || req.Subscription.Endpoint == "" || req.Subscription.Keys.P256DH == "" || req.Subscription.Keys.Auth == "" {
		writeError(w, r, 400, "invalid_request", "Invalid push subscription")
		return
	}
	if err := pushsender.ValidateEndpoint(r.Context(), req.Subscription.Endpoint); err != nil {
		writeError(w, r, 422, "invalid_endpoint", "Push endpoint is not allowed")
		return
	}
	p256dh, err := security.Encrypt(encryptionKey, req.Subscription.Keys.P256DH)
	if err != nil {
		writeError(w, r, 422, "encryption_unavailable", "Push subscription encryption is not configured")
		return
	}
	auth, err := security.Encrypt(encryptionKey, req.Subscription.Keys.Auth)
	if err != nil {
		writeError(w, r, 422, "encryption_unavailable", "Push subscription encryption is not configured")
		return
	}
	var x pushRecord
	var created bool
	err = db.QueryRow(r.Context(), `INSERT INTO push_subscriptions(device_id,endpoint,p256dh,auth,expiration_time) SELECT id,$2,$3,$4,$5 FROM devices WHERE id=$1 AND enabled AND revoked_at IS NULL ON CONFLICT(endpoint) DO UPDATE SET device_id=EXCLUDED.device_id,p256dh=EXCLUDED.p256dh,auth=EXCLUDED.auth,expiration_time=EXCLUDED.expiration_time,disabled_at=NULL,updated_at=now() RETURNING id,device_id,endpoint,expiration_time,created_at,(xmax=0)`, req.DeviceID, req.Subscription.Endpoint, p256dh, auth, req.Subscription.ExpirationTime).Scan(&x.ID, &x.DeviceID, &x.Endpoint, &x.ExpirationTime, &x.CreatedAt, &created)
	if err != nil {
		writeError(w, r, 422, "invalid_device", "Device not found or subscription could not be stored")
		return
	}
	status := 200
	if created {
		status = 201
	}
	writeJSON(w, status, map[string]any{"data": x})
}
func deletePushSubscription(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "subscription_id")
	if !ok {
		return
	}
	tag, err := db.Exec(r.Context(), `UPDATE push_subscriptions SET disabled_at=now(),updated_at=now() WHERE id=$1 AND disabled_at IS NULL`, id)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to delete subscription")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, r, 404, "not_found", "Subscription not found")
		return
	}
	w.WriteHeader(204)
}
