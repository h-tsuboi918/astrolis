package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/h-tsuboi918/astrolis/internal/model"
	"github.com/h-tsuboi918/astrolis/internal/simulation"
)

type traceTestStore struct {
	Store
	doc *model.Snapshot
}

func (s traceTestStore) Load(context.Context, string, string) (*model.Snapshot, error) {
	return s.doc, nil
}

func TestTraceAddressSpaces(t *testing.T) {
	f, err := os.Open("../../examples/hybrid-overlapping-nat.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	doc, err := model.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	doc.SetResourceID("addressSpaces", "aws-prod", "b822ff82-f87b-40c1-9ba9-559c57f98ea1")
	handler, err := New(traceTestStore{doc: doc}, Config{Address: "127.0.0.1:8080", AuthMode: "none", AllowNoAuth: true})
	if err != nil {
		t.Fatal(err)
	}
	const id = "8d225fb5-e5d3-4fec-b50b-1b985444b862"
	for _, tc := range []struct {
		name, src, srcIP, dst, dstIP, status, detail string
	}{
		{"情報不足", "onprem-prod", "10.0.1.25", "aws-prod", "10.0.10.10", "indeterminate", ""},
		{"到達可能", "aws-prod", "10.0.10.10", "azure-hub", "10.50.1.10", "reachable", ""},
		{"到達不能", "aws-prod", "10.0.10.10", "aws-dev", "10.0.0.50", "unreachable", ""},
		{"既存の空間 ID", doc.ResourceID("addressSpaces", "aws-prod"), "10.0.10.10", "azure-hub", "10.50.1.10", "reachable", ""},
		{"未登録の送信元", "missing", "10.0.10.10", "aws-prod", "10.0.10.10", "", "送信元のアドレス空間が見つかりません"},
		{"未登録の宛先", "aws-prod", "10.0.10.10", "missing", "10.0.10.10", "", "宛先のアドレス空間が見つかりません"},
		{"空文字", "", "10.0.10.10", "aws-prod", "10.0.10.10", "", "送信元と宛先の空間"},
		{"制御文字", "aws-prod\n", "10.0.10.10", "aws-prod", "10.0.10.10", "", "送信元と宛先の空間"},
		{"長すぎるキー", "aws-prod", "10.0.10.10", strings.Repeat("a", 300), "10.0.10.10", "", "送信元と宛先の空間"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, err := json.Marshal(simulation.Request{
				SrcSpaceID: tc.src, SrcIP: tc.srcIP,
				DstSpaceID: tc.dst, DstIP: tc.dstIP, DstPort: 443, Protocol: "tcp",
			})
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "/api/v1/workspaces/"+id+"/snapshots/"+id+"/simulate/trace", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if tc.detail != "" {
				if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.detail) {
					t.Fatalf("入力エラーの応答が不正です (%d): %s", rec.Code, rec.Body.String())
				}
				return
			}
			if rec.Code != http.StatusOK {
				t.Fatalf("経路解析の HTTP 応答が不正です (%d): %s", rec.Code, rec.Body.String())
			}
			var result simulation.Result
			if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.Status != tc.status {
				t.Fatalf("経路解析の応答が不正です (%d、%s): %s", rec.Code, result.Status, rec.Body.String())
			}
		})
	}
}
