package consumer

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	amf_context "github.com/free5gc/amf/internal/context"
	"github.com/free5gc/openapi/models"
	Npcf_UEPolicy "github.com/free5gc/openapi/pcf/UEPolicyControl"
)

// #WNC UE-POLICY-ASSOC/DELETE - newH2cPcf starts a stub PCF that answers with `handler`
// over h2c, HTTP/2 without TLS.  The openapi client of the AMF sends HTTP/2 without TLS
// to an `http://` URI, so a plain `httptest.NewServer` stub, which speaks HTTP/1.1
// only, makes the client fail with "http2: frame too large".
func newH2cPcf(handler http.HandlerFunc) *httptest.Server {
	return httptest.NewServer(h2c.NewHandler(handler, &http2.Server{}))
}

// #WNC UE-POLICY-ASSOC/DELETE - newUePolicyTestUe builds an AmfUe that holds the UE
// policy association `imsi-310260000013069-1` of the PCF at `pcfUri`, the way
// `UEPolicyControlCreate` leaves the AmfUe after a create.
func newUePolicyTestUe(pcfUri string) *amf_context.AmfUe {
	return &amf_context.AmfUe{
		Supi:                  "imsi-310260000013069",
		PcfUri:                pcfUri,
		UePolicyAssociationId: "imsi-310260000013069-1",
		UePolicyUri:           pcfUri + "/npcf-ue-policy-control/v1/policies/imsi-310260000013069-1",
		UePolicyAssociation:   &models.PcfUePolicyControlPolicyAssociation{},
	}
}

// #WNC UE-POLICY-ASSOC/DELETE - TestUEPolicyControlDeleteSuccess checks that
// `UEPolicyControlDelete` sends DELETE to the individual UE policy association of the
// stub PCF, and clears `UePolicyAssociationId`, `UePolicyUri` and `UePolicyAssociation`
// after the 204 answer of the stub PCF.
func TestUEPolicyControlDeleteSuccess(t *testing.T) {
	var gotMethod, gotPath string
	pcf := newH2cPcf(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusNoContent)
	}))
	defer pcf.Close()

	s := &npcfService{UEPolicyClients: make(map[string]*Npcf_UEPolicy.APIClient)}
	ue := newUePolicyTestUe(pcf.URL)

	problem, err := s.UEPolicyControlDelete(ue)

	require.Nil(t, problem)
	require.NoError(t, err)
	require.Equal(t, http.MethodDelete, gotMethod)
	require.Equal(t, "/npcf-ue-policy-control/v1/policies/imsi-310260000013069-1", gotPath)
	require.Empty(t, ue.UePolicyAssociationId)
	require.Empty(t, ue.UePolicyUri)
	require.Nil(t, ue.UePolicyAssociation)
}

// #WNC UE-POLICY-ASSOC/DELETE - TestUEPolicyControlDeleteNotFound checks that
// `UEPolicyControlDelete` returns the problem details of a 404 answer, and keeps the UE
// policy fields of the AmfUe, because the PCF did not confirm the delete.
func TestUEPolicyControlDeleteNotFound(t *testing.T) {
	pcf := newH2cPcf(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusNotFound)
		_, writeErr := w.Write([]byte(`{"status":404,"cause":"CONTEXT_NOT_FOUND"}`))
		require.NoError(t, writeErr)
	}))
	defer pcf.Close()

	s := &npcfService{UEPolicyClients: make(map[string]*Npcf_UEPolicy.APIClient)}
	ue := newUePolicyTestUe(pcf.URL)

	problem, err := s.UEPolicyControlDelete(ue)

	require.NoError(t, err)
	require.NotNil(t, problem)
	require.Equal(t, int32(http.StatusNotFound), problem.Status)
	require.Equal(t, "imsi-310260000013069-1", ue.UePolicyAssociationId)
	require.NotNil(t, ue.UePolicyAssociation)
}

// #WNC UE-POLICY-ASSOC/DELETE - TestUEPolicyControlDeleteNoAssociation checks that
// `UEPolicyControlDelete` sends nothing when `UePolicyAssociationId` is empty, e.g.
// after a create that got no association ID back.
func TestUEPolicyControlDeleteNoAssociation(t *testing.T) {
	called := false
	pcf := newH2cPcf(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	}))
	defer pcf.Close()

	s := &npcfService{UEPolicyClients: make(map[string]*Npcf_UEPolicy.APIClient)}
	ue := newUePolicyTestUe(pcf.URL)
	ue.UePolicyAssociationId = ""

	problem, err := s.UEPolicyControlDelete(ue)

	require.Nil(t, problem)
	require.NoError(t, err)
	require.False(t, called)
}
