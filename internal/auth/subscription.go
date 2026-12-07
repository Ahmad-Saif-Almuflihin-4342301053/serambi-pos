package auth

import "time"

const GracePeriod = 3 * 24 * time.Hour

// ResolveSubscriptionStatus computes the effective tenant subscription state at `now`.
// After trial or paid subscription expiry, the tenant gets a 3-day GRACE window before READ_ONLY.
func ResolveSubscriptionStatus(storedStatus string, trialEndsAt time.Time, subEndsAt *time.Time, now time.Time) string {
	switch storedStatus {
	case "SUSPENDED":
		return "SUSPENDED"
	case "READ_ONLY":
		return "READ_ONLY"
	case "ACTIVE":
		if subEndsAt == nil || !now.After(*subEndsAt) {
			return "ACTIVE"
		}
		if !now.After(subEndsAt.Add(GracePeriod)) {
			return "GRACE"
		}
		return "READ_ONLY"
	case "GRACE":
		ref := trialEndsAt
		if subEndsAt != nil {
			ref = *subEndsAt
		}
		if !now.After(ref.Add(GracePeriod)) {
			return "GRACE"
		}
		return "READ_ONLY"
	default: // TRIAL
		if !now.After(trialEndsAt) {
			return "TRIAL"
		}
		if !now.After(trialEndsAt.Add(GracePeriod)) {
			return "GRACE"
		}
		return "READ_ONLY"
	}
}
