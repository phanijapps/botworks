package eino

func (p *historyPolicy) hasFeeds() bool {
	if p == nil {
		return false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.feedInspected || len(p.feeds) != 0
}

func (p *historyPolicy) markFeedInspected() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.feedInspected = true
	p.mu.Unlock()
}
