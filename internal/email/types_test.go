package email

import (
	"encoding/json"
	"testing"
	"time"
)

func TestEmailStatusConstants(t *testing.T) {
	tests := []struct {
		status   EmailStatus
		expected string
	}{
		{StatusPending, "PENDING"},
		{StatusSent, "SENT"},
		{StatusFailed, "FAILED"},
	}

	for _, tt := range tests {
		t.Run(tt.expected, func(t *testing.T) {
			if string(tt.status) != tt.expected {
				t.Errorf("EmailStatus = %q, want %q", tt.status, tt.expected)
			}
		})
	}
}

func TestSMTPConfig_Validate(t *testing.T) {
	tests := []struct {
		name        string
		config      SMTPConfig
		expectError bool
		errorMsg    string
	}{
		{
			name: "Valid config",
			config: SMTPConfig{
				Host:      "smtp.example.com",
				Port:      587,
				FromEmail: "noreply@example.com",
			},
			expectError: false,
		},
		{
			name: "Missing host",
			config: SMTPConfig{
				Host:      "",
				Port:      587,
				FromEmail: "noreply@example.com",
			},
			expectError: true,
			errorMsg:    "SMTP host is required",
		},
		{
			name: "Zero port",
			config: SMTPConfig{
				Host:      "smtp.example.com",
				Port:      0,
				FromEmail: "noreply@example.com",
			},
			expectError: true,
			errorMsg:    "invalid SMTP port",
		},
		{
			name: "Negative port",
			config: SMTPConfig{
				Host:      "smtp.example.com",
				Port:      -1,
				FromEmail: "noreply@example.com",
			},
			expectError: true,
			errorMsg:    "invalid SMTP port",
		},
		{
			name: "Port too high",
			config: SMTPConfig{
				Host:      "smtp.example.com",
				Port:      65536,
				FromEmail: "noreply@example.com",
			},
			expectError: true,
			errorMsg:    "invalid SMTP port",
		},
		{
			name: "Missing from email",
			config: SMTPConfig{
				Host:      "smtp.example.com",
				Port:      587,
				FromEmail: "",
			},
			expectError: true,
			errorMsg:    "from email is required",
		},
		{
			name: "Valid port 25",
			config: SMTPConfig{
				Host:      "smtp.example.com",
				Port:      25,
				FromEmail: "noreply@example.com",
			},
			expectError: false,
		},
		{
			name: "Valid port 465",
			config: SMTPConfig{
				Host:      "smtp.example.com",
				Port:      465,
				FromEmail: "noreply@example.com",
			},
			expectError: false,
		},
		{
			name: "Valid max port",
			config: SMTPConfig{
				Host:      "smtp.example.com",
				Port:      65535,
				FromEmail: "noreply@example.com",
			},
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.config.Validate()
			if tt.expectError {
				if err == nil {
					t.Errorf("Validate() expected error containing %q, got nil", tt.errorMsg)
				} else if err.Error() != tt.errorMsg {
					t.Errorf("Validate() error = %q, want %q", err.Error(), tt.errorMsg)
				}
			} else if err != nil {
				t.Errorf("Validate() unexpected error: %v", err)
			}
		})
	}
}

func TestSMTPConfig_IsConfigured(t *testing.T) {
	tests := []struct {
		name     string
		config   SMTPConfig
		expected bool
	}{
		{
			name: "Fully configured",
			config: SMTPConfig{
				Host:      "smtp.example.com",
				Port:      587,
				FromEmail: "noreply@example.com",
			},
			expected: true,
		},
		{
			name: "Missing host",
			config: SMTPConfig{
				Host:      "",
				Port:      587,
				FromEmail: "noreply@example.com",
			},
			expected: false,
		},
		{
			name: "Zero port",
			config: SMTPConfig{
				Host:      "smtp.example.com",
				Port:      0,
				FromEmail: "noreply@example.com",
			},
			expected: false,
		},
		{
			name: "Missing from email",
			config: SMTPConfig{
				Host:      "smtp.example.com",
				Port:      587,
				FromEmail: "",
			},
			expected: false,
		},
		{
			name:     "Empty config",
			config:   SMTPConfig{},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.config.IsConfigured()
			if result != tt.expected {
				t.Errorf("IsConfigured() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestSMTPConfig_JSONSerialization(t *testing.T) {
	config := SMTPConfig{
		Host:      "smtp.example.com",
		Port:      587,
		Username:  "user@example.com",
		Password:  "secret",
		FromEmail: "noreply@example.com",
		FromName:  "Linchpin",
		UseTLS:    true,
	}

	data, err := json.Marshal(config)
	if err != nil {
		t.Fatalf("Failed to marshal SMTPConfig: %v", err)
	}

	var parsed SMTPConfig
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("Failed to unmarshal SMTPConfig: %v", err)
	}

	if parsed.Host != config.Host {
		t.Errorf("Host = %q, want %q", parsed.Host, config.Host)
	}
	if parsed.Port != config.Port {
		t.Errorf("Port = %d, want %d", parsed.Port, config.Port)
	}
	if parsed.UseTLS != config.UseTLS {
		t.Errorf("UseTLS = %v, want %v", parsed.UseTLS, config.UseTLS)
	}
}

func TestEmailLog_JSONSerialization(t *testing.T) {
	sentAt := time.Now()
	log := EmailLog{
		ID:             "log-123",
		TenantID:       "tenant-1",
		EmailType:      "INVOICE_SEND",
		RecipientEmail: "customer@example.com",
		RecipientName:  "John Doe",
		Subject:        "Invoice INV-001",
		Status:         StatusSent,
		SentAt:         &sentAt,
		CreatedAt:      time.Now(),
	}

	data, err := json.Marshal(log)
	if err != nil {
		t.Fatalf("Failed to marshal EmailLog: %v", err)
	}

	var parsed EmailLog
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("Failed to unmarshal EmailLog: %v", err)
	}

	if parsed.ID != log.ID {
		t.Errorf("ID = %q, want %q", parsed.ID, log.ID)
	}
	if parsed.Status != log.Status {
		t.Errorf("Status = %q, want %q", parsed.Status, log.Status)
	}
}

func TestEmailSentResponse_JSONSerialization(t *testing.T) {
	response := EmailSentResponse{
		Success: true,
		LogID:   "log-123",
		Message: "Email sent successfully",
	}

	data, err := json.Marshal(response)
	if err != nil {
		t.Fatalf("Failed to marshal EmailSentResponse: %v", err)
	}

	var parsed EmailSentResponse
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("Failed to unmarshal EmailSentResponse: %v", err)
	}

	if parsed.Success != response.Success {
		t.Errorf("Success = %v, want %v", parsed.Success, response.Success)
	}
	if parsed.LogID != response.LogID {
		t.Errorf("LogID = %q, want %q", parsed.LogID, response.LogID)
	}
}

func TestTestSMTPResponse_JSONSerialization(t *testing.T) {
	response := TestSMTPResponse{
		Success: false,
		Message: "Connection failed",
	}

	data, err := json.Marshal(response)
	if err != nil {
		t.Fatalf("Failed to marshal TestSMTPResponse: %v", err)
	}

	var parsed TestSMTPResponse
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("Failed to unmarshal TestSMTPResponse: %v", err)
	}

	if parsed.Success != response.Success {
		t.Errorf("Success = %v, want %v", parsed.Success, response.Success)
	}
	if parsed.Message != response.Message {
		t.Errorf("Message = %q, want %q", parsed.Message, response.Message)
	}
}

func TestUpdateSMTPConfigRequest_JSONSerialization(t *testing.T) {
	req := UpdateSMTPConfigRequest{
		Host:      "smtp.example.com",
		Port:      587,
		Username:  "user",
		Password:  "pass",
		FromEmail: "from@example.com",
		FromName:  "Sender",
		UseTLS:    true,
	}

	data, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("Failed to marshal UpdateSMTPConfigRequest: %v", err)
	}

	var parsed UpdateSMTPConfigRequest
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("Failed to unmarshal UpdateSMTPConfigRequest: %v", err)
	}

	if parsed.Host != req.Host {
		t.Errorf("Host = %q, want %q", parsed.Host, req.Host)
	}
	if parsed.Port != req.Port {
		t.Errorf("Port = %d, want %d", parsed.Port, req.Port)
	}
}

func TestTestSMTPRequest_JSONSerialization(t *testing.T) {
	req := TestSMTPRequest{
		RecipientEmail: "test@example.com",
	}

	data, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("Failed to marshal TestSMTPRequest: %v", err)
	}

	var parsed TestSMTPRequest
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("Failed to unmarshal TestSMTPRequest: %v", err)
	}

	if parsed.RecipientEmail != req.RecipientEmail {
		t.Errorf("RecipientEmail = %q, want %q", parsed.RecipientEmail, req.RecipientEmail)
	}
}

func TestNewService(t *testing.T) {
	service := NewService(nil)
	if service == nil {
		t.Error("NewService() returned nil")
	}
}
