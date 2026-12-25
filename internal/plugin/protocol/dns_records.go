package protocol

// DNSRecord is a record returned by a DNS provider.
type DNSRecord struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Name     string `json:"name"`
	Content  string `json:"content"`
	TTL      int    `json:"ttl"`
	Line     string `json:"line,omitempty"`
	Priority *int   `json:"priority,omitempty"`
	Weight   *int   `json:"weight,omitempty"`
	Proxied  *bool  `json:"proxied,omitempty"`
	Comment  string `json:"comment,omitempty"`
}

// DNSRecordInput is the desired state of a record.
type DNSRecordInput struct {
	Type     string  `json:"type"`
	Name     string  `json:"name"`
	Content  string  `json:"content"`
	TTL      int     `json:"ttl"`
	Line     *string `json:"line,omitempty"`
	Priority *int    `json:"priority,omitempty"`
	Weight   *int    `json:"weight,omitempty"`
	Proxied  *bool   `json:"proxied,omitempty"`
	Comment  string  `json:"comment,omitempty"`
}

// DNSRecordsListParams lists records, optionally filtering by type and name.
type DNSRecordsListParams struct {
	Provider string            `json:"provider"`
	Config   map[string]string `json:"config"`
	Domain   string            `json:"domain"`
	Type     string            `json:"type,omitempty"`
	Name     string            `json:"name,omitempty"`
}

type DNSRecordsListResult struct {
	Records []DNSRecord `json:"records"`
}

type DNSRecordsCreateParams struct {
	Provider string            `json:"provider"`
	Config   map[string]string `json:"config"`
	Domain   string            `json:"domain"`
	Record   DNSRecordInput    `json:"record"`
}

type DNSRecordsUpdateParams struct {
	Provider string            `json:"provider"`
	Config   map[string]string `json:"config"`
	Domain   string            `json:"domain"`
	ID       string            `json:"id"`
	Record   DNSRecordInput    `json:"record"`
}

type DNSRecordsDeleteParams struct {
	Provider string            `json:"provider"`
	Config   map[string]string `json:"config"`
	Domain   string            `json:"domain"`
	ID       string            `json:"id"`
}

type DNSRecordsResult struct {
	Record DNSRecord `json:"record"`
}
