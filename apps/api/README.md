# Backend workspace

Go API و Worker در این ماژول قرار می‌گیرند. هر process در `cmd/` نقطه ورود مستقل دارد. transport و زیرساخت در `internal/` قرار می‌گیرند و ماژول‌های دامنه قراردادهای خود را نگه می‌دارند. نمونه‌های Phase 0 ماژول مستقل `harness/spikes/integration` هستند.
