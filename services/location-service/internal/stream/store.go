package stream

import (
	"sort"
	"sync"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/traffic"
)

type stateKey struct {
	graphVersion string
	traversalKey int64
	vehicleType  string
}

// StateStore giữ trạng thái tắc nghẽn mới nhất của từng đoạn đường trong RAM.
// Dữ liệu mất khi service khởi động lại; lịch sử thuộc về bước lưu trữ sau.
type StateStore struct {
	mu     sync.RWMutex
	states map[stateKey]traffic.CongestionState
}

func NewStateStore() *StateStore {
	return &StateStore{states: make(map[stateKey]traffic.CongestionState)}
}

// Update ghi đè bằng trạng thái có cửa sổ mới hơn cho cùng đoạn đường và loại xe.
func (store *StateStore) Update(states ...traffic.CongestionState) {
	store.mu.Lock()
	defer store.mu.Unlock()
	for _, state := range states {
		key := stateKey{state.GraphVersion, state.TraversalKey, state.VehicleType}
		if current, exists := store.states[key]; exists && state.WindowStart.Before(current.WindowStart) {
			continue
		}
		store.states[key] = state
	}
}

// Snapshot trả về bản sao, sắp theo điểm tắc nghẽn giảm dần.
// level rỗng nghĩa là không lọc.
func (store *StateStore) Snapshot(level traffic.CongestionLevel) []traffic.CongestionState {
	store.mu.RLock()
	result := make([]traffic.CongestionState, 0, len(store.states))
	for _, state := range store.states {
		if level == "" || state.Level == level {
			result = append(result, state)
		}
	}
	store.mu.RUnlock()

	sort.Slice(result, func(i, j int) bool {
		if result[i].CongestionScore != result[j].CongestionScore {
			return result[i].CongestionScore > result[j].CongestionScore
		}
		return result[i].TraversalKey < result[j].TraversalKey
	})
	return result
}
