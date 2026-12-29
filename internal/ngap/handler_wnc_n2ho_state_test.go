package ngap

import (
	"testing"

	"github.com/stretchr/testify/require"

	amf_context "github.com/free5gc/amf/internal/context"
	ngap_message "github.com/free5gc/amf/internal/ngap/message"
	ngaptesting "github.com/free5gc/amf/internal/ngap/testing"
	"github.com/free5gc/amf/pkg/factory"
	"github.com/free5gc/ngap"
	"github.com/free5gc/ngap/ngapType"
	"github.com/free5gc/openapi/models"
)

// #WNC N2HO-STATE/TEST - the tests in this file allocate AMF-UE-NGAP-IDs from the
// package-level generator, which never resets.  `TestHandleInitialUEMessage` in
// handler_test.go expects the IDs to start at 1, so this file name sorts after
// handler_test.go.

// #WNC N2HO-STATE/TEST - n2hoFixture holds one AmfUe in the procedure state
// `N2Handover`, a source RanUe attached to the AmfUe, and the connection stub that
// records every NGAP message the AMF sends.
type n2hoFixture struct {
	connStub *ngaptesting.SctpConnStub
	ran      *amf_context.AmfRan
	amfUe    *amf_context.AmfUe
	sourceUe *amf_context.RanUe
}

// #WNC N2HO-STATE/TEST - newN2hoFixture builds `n2hoFixture` with the fields that
// `BuildHandoverRequest` reads from the AmfUe: the subscribed UE-AMBR, a 2-byte UE
// security capability, `NCC` and a 32-byte `NH`.
func newN2hoFixture(t *testing.T) *n2hoFixture {
	t.Helper()
	factory.AmfConfig = &factory.Config{Configuration: &factory.Configuration{}}
	NewAmfContext(amf_context.GetSelf())
	connStub := new(ngaptesting.SctpConnStub)
	ran := NewAmfRan(connStub)

	amfUe := amf_context.GetSelf().NewAmfUe("imsi-310260000013069")
	amfUe.AccessAndMobilitySubscriptionData = &models.AccessAndMobilitySubscriptionData{
		SubscribedUeAmbr: &models.AmbrRm{Uplink: "1 Gbps", Downlink: "2 Gbps"},
	}
	amfUe.UESecurityCapability.Buffer = []uint8{0xf0, 0xf0}
	amfUe.NCC = 1
	amfUe.NH = make([]byte, 32)

	sourceUe, err := ran.NewRanUe(65544)
	require.NoError(t, err)
	amfUe.AttachRanUe(sourceUe)
	setN2Handover(amfUe, sourceUe)
	return &n2hoFixture{connStub: connStub, ran: ran, amfUe: amfUe, sourceUe: sourceUe}
}

// #WNC N2HO-STATE/TEST - setN2Handover puts `amfUe` in the procedure state that
// `handleHandoverRequiredMain` sets before the AMF sends a Handover Request.
func setN2Handover(amfUe *amf_context.AmfUe, sourceUe *amf_context.RanUe) {
	amfUe.SetOnGoing(sourceUe.Ran.AnType, &amf_context.OnGoing{
		Procedure: amf_context.OnGoingProcedureN2Handover,
	})
}

// #WNC N2HO-STATE/TEST - attachTarget creates a target RanUe without a RAN UE NGAP ID
// and links the target RanUe to `f.sourceUe`, the way `SendHandoverRequest` does.
func (f *n2hoFixture) attachTarget(t *testing.T) *amf_context.RanUe {
	t.Helper()
	targetUe, err := f.ran.NewRanUe(amf_context.RanUeNgapIdUnspecified)
	require.NoError(t, err)
	amf_context.AttachSourceUeTargetUe(f.sourceUe, targetUe)
	return targetUe
}

// #WNC N2HO-STATE/TEST - sentProcedureCodes returns the NGAP procedure code of every
// message in `connStub.MsgList`, whatever the PDU type of the message.
func sentProcedureCodes(t *testing.T, connStub *ngaptesting.SctpConnStub) []int64 {
	t.Helper()
	codes := make([]int64, 0, len(connStub.MsgList))
	for _, raw := range connStub.MsgList {
		pdu, err := ngap.Decoder(raw)
		require.NoError(t, err)
		switch {
		case pdu.InitiatingMessage != nil:
			codes = append(codes, pdu.InitiatingMessage.ProcedureCode.Value)
		case pdu.SuccessfulOutcome != nil:
			codes = append(codes, pdu.SuccessfulOutcome.ProcedureCode.Value)
		case pdu.UnsuccessfulOutcome != nil:
			codes = append(codes, pdu.UnsuccessfulOutcome.ProcedureCode.Value)
		}
	}
	return codes
}

// #WNC N2HO-STATE/TEST - sendTestHandoverRequest calls `SendHandoverRequest` with one
// PDU session and a non-empty source to target transparent container, so the Handover
// Request encodes.
func sendTestHandoverRequest(f *n2hoFixture) {
	list := ngapType.PDUSessionResourceSetupListHOReq{
		List: []ngapType.PDUSessionResourceSetupItemHOReq{{
			PDUSessionID:            ngapType.PDUSessionID{Value: 1},
			SNSSAI:                  ngapType.SNSSAI{SST: ngapType.SST{Value: []byte{0x01}}},
			HandoverRequestTransfer: []byte{0x00},
		}},
	}
	cause := ngapType.Cause{
		Present: ngapType.CausePresentRadioNetwork,
		RadioNetwork: &ngapType.CauseRadioNetwork{
			Value: ngapType.CauseRadioNetworkPresentHandoverDesirableForRadioReason,
		},
	}
	container := ngapType.SourceToTargetTransparentContainer{Value: []byte{0x00}}
	ngap_message.SendHandoverRequest(f.sourceUe, f.ran, cause, list, container, false)
}

func onGoingOf(f *n2hoFixture) amf_context.OnGoingProcedure {
	return f.amfUe.OnGoing(f.sourceUe.Ran.AnType).Procedure
}

// #WNC N2HO-STATE/TEST - TestN2hoRemoveTargetClearsLink checks Fix 1: an
// ErrorIndication that removes the target RanUe also clears `TargetUe` on the source
// RanUe.
func TestN2hoRemoveTargetClearsLink(t *testing.T) {
	savedConfig := factory.AmfConfig
	defer func() { factory.AmfConfig = savedConfig }()
	f := newN2hoFixture(t)
	targetUe := f.attachTarget(t)

	removeRanUeByInvalidId(f.ran, targetUe, "ErrorIndication")

	require.Nil(t, f.sourceUe.TargetUe)
	require.Same(t, f.sourceUe, f.amfUe.RanUe[f.sourceUe.Ran.AnType])
}

// #WNC N2HO-STATE/TEST - TestN2hoStaleTargetSendsHandoverRequest checks Fix 2 for the
// stale case: the old target RanUe is gone from the RanUe pool, so the AMF clears the
// link and sends the Handover Request.
func TestN2hoStaleTargetSendsHandoverRequest(t *testing.T) {
	savedConfig := factory.AmfConfig
	defer func() { factory.AmfConfig = savedConfig }()
	f := newN2hoFixture(t)
	staleUe := f.attachTarget(t)
	// #WNC N2HO-STATE/TEST - remove the target RanUe the way stock
	// `removeRanUeByInvalidId` did, with no detach, so `f.sourceUe.TargetUe` keeps
	// pointing at the removed RanUe.
	staleUe.DetachAmfUe()
	require.NoError(t, staleUe.Remove())

	sendTestHandoverRequest(f)

	require.Equal(t, []int64{ngapType.ProcedureCodeHandoverResourceAllocation},
		sentProcedureCodes(t, f.connStub))
	require.NotNil(t, f.sourceUe.TargetUe)
	require.NotSame(t, staleUe, f.sourceUe.TargetUe)
	require.Equal(t, amf_context.OnGoingProcedureN2Handover, onGoingOf(f))
}

// #WNC N2HO-STATE/TEST - TestN2hoLiveTargetSendsPreparationFailure checks Fix 2 for a
// real duplicate: the old target RanUe still exists, so the AMF answers Handover
// Preparation Failure and resets the procedure state.
func TestN2hoLiveTargetSendsPreparationFailure(t *testing.T) {
	savedConfig := factory.AmfConfig
	defer func() { factory.AmfConfig = savedConfig }()
	f := newN2hoFixture(t)
	liveUe := f.attachTarget(t)

	sendTestHandoverRequest(f)

	require.Equal(t, []int64{ngapType.ProcedureCodeHandoverPreparation},
		sentProcedureCodes(t, f.connStub))
	require.Same(t, liveUe, f.sourceUe.TargetUe)
	require.Equal(t, amf_context.OnGoingProcedureNothing, onGoingOf(f))
}

// #WNC N2HO-STATE/TEST - TestN2hoCancelWithoutTarget checks Fix 3 when `TargetUe` is
// nil:  the AMF acknowledges the HandoverCancel and resets the procedure state.
func TestN2hoCancelWithoutTarget(t *testing.T) {
	savedConfig := factory.AmfConfig
	defer func() { factory.AmfConfig = savedConfig }()
	f := newN2hoFixture(t)

	handleHandoverCancelMain(f.ran, f.sourceUe, nil)

	require.Equal(t, []int64{ngapType.ProcedureCodeHandoverCancel},
		sentProcedureCodes(t, f.connStub))
	require.Equal(t, amf_context.OnGoingProcedureNothing, onGoingOf(f))
}

// #WNC N2HO-STATE/TEST - TestN2hoCancelWithTarget checks Fix 3 with a live target: the
// AMF releases the target, acknowledges the cancel, clears the link and resets the
// state.
func TestN2hoCancelWithTarget(t *testing.T) {
	savedConfig := factory.AmfConfig
	defer func() { factory.AmfConfig = savedConfig }()
	f := newN2hoFixture(t)
	f.attachTarget(t)

	handleHandoverCancelMain(f.ran, f.sourceUe, nil)

	require.Equal(t, []int64{ngapType.ProcedureCodeUEContextRelease, ngapType.ProcedureCodeHandoverCancel},
		sentProcedureCodes(t, f.connStub))
	require.Nil(t, f.sourceUe.TargetUe)
	require.Equal(t, amf_context.OnGoingProcedureNothing, onGoingOf(f))
}

// #WNC N2HO-STATE/TEST - TestN2hoReleaseCompleteOfTarget checks the guard in
// `handleUEContextReleaseCompleteMain`: a UE Context Release Complete for the target
// RanUe of a handover removes only the target RanUe, keeps the source RanUe attached to
// the AmfUe, and does not panic on the nil `TargetUe` of the target RanUe.
func TestN2hoReleaseCompleteOfTarget(t *testing.T) {
	savedConfig := factory.AmfConfig
	defer func() { factory.AmfConfig = savedConfig }()
	f := newN2hoFixture(t)
	targetUe := f.attachTarget(t)
	targetUe.ReleaseAction = amf_context.UeContextReleaseHandover

	require.NotPanics(t, func() {
		handleUEContextReleaseCompleteMain(f.ran, targetUe, nil, nil, nil, nil)
	})

	require.Nil(t, amf_context.GetSelf().RanUeFindByAmfUeNgapID(targetUe.AmfUeNgapId))
	require.Nil(t, f.sourceUe.TargetUe)
	require.Same(t, f.sourceUe, f.amfUe.RanUe[f.sourceUe.Ran.AnType])
}

// #WNC N2HO-STATE/TEST - TestN2hoTest26Replay replays the order of the live failure: a
// failed handover whose target an ErrorIndication removed, a second HandoverRequired,
// and a HandoverCancel.  The procedure state must end at `Nothing`, so
// N1N2MessageTransfer no longer answers 409 TEMPORARY_REJECT_HANDOVER_ONGOING.
func TestN2hoTest26Replay(t *testing.T) {
	savedConfig := factory.AmfConfig
	defer func() { factory.AmfConfig = savedConfig }()
	f := newN2hoFixture(t)
	firstTarget := f.attachTarget(t)
	f.amfUe.SetOnGoing(f.sourceUe.Ran.AnType, &amf_context.OnGoing{
		Procedure: amf_context.OnGoingProcedureNothing,
	})

	removeRanUeByInvalidId(f.ran, firstTarget, "ErrorIndication")
	setN2Handover(f.amfUe, f.sourceUe)
	sendTestHandoverRequest(f)
	handleHandoverCancelMain(f.ran, f.sourceUe, nil)

	require.Equal(t, amf_context.OnGoingProcedureNothing, onGoingOf(f))
	require.Nil(t, f.sourceUe.TargetUe)
}
