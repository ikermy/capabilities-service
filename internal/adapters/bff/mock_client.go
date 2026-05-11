package bff

import (
	"context"

	"github.com/ikermy/capabilities-service/internal/domain"
)

// MockClient — заглушка BffClient для локальной разработки без BFF (п.14.1 ТЗ).
// Используется если BFF_URL не задан.
type MockClient struct{}

func NewMockClient() *MockClient { return &MockClient{} }

func (m *MockClient) GenerateRaw(_ context.Context, _, _ string) (string, error) {
	return "https://cdn.example.com/demo/mock_barcode.png", nil
}

func (m *MockClient) GetRevisions(_ context.Context) ([]domain.RevisionConfig, error) {
	return []domain.RevisionConfig{
		{Name: "US_CA_08292017", DisplayName: "California Driver License (2017)", State: "CA", Country: "US", Enabled: true},
		{Name: "US_AZ_01012016", DisplayName: "Arizona Driver License (2016)", State: "AZ", Country: "US", Enabled: true},
	}, nil
}

func (m *MockClient) GetRevisionSchema(_ context.Context, _ string) ([]domain.FieldConfig, error) {
	return []domain.FieldConfig{
		{Name: "firstName", Code: "DAC", Required: true},
		{Name: "lastName", Code: "DCS", Required: true},
		{Name: "dateOfBirth", Code: "DBB", Required: true},
		{Name: "documentNumber", Code: "DAQ", Required: true},
	}, nil
}

