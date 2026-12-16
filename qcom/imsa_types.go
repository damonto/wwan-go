package qcom

// IMSRegistrationStatus is the QMI IMSA registration state.
type IMSRegistrationStatus uint32

const (
	IMSRegistrationStatusNotRegistered IMSRegistrationStatus = 0
	IMSRegistrationStatusRegistering   IMSRegistrationStatus = 1
	IMSRegistrationStatusRegistered    IMSRegistrationStatus = 2
	IMSRegistrationStatusLimited       IMSRegistrationStatus = 3
)

// IMSServiceStatus is the QMI IMSA per-service availability state.
type IMSServiceStatus uint32

const (
	IMSServiceStatusNoService      IMSServiceStatus = 0
	IMSServiceStatusLimitedService IMSServiceStatus = 1
	IMSServiceStatusFullService    IMSServiceStatus = 2
)

// IMSServiceRAT is the access technology used by an IMS service.
type IMSServiceRAT uint32

const (
	IMSServiceRATWLAN  IMSServiceRAT = 0
	IMSServiceRATWWAN  IMSServiceRAT = 1
	IMSServiceRATIWLAN IMSServiceRAT = 2
)

// IMSAStatus contains IMS registration and VoIP service information from QMI IMSA.
type IMSAStatus struct {
	RegistrationKnown             bool
	Registration                  IMSRegistrationStatus
	FailureCodeKnown              bool
	FailureCode                   uint16
	RegistrationErrorMessageKnown bool
	RegistrationErrorMessage      string
	RegistrationRATKnown          bool
	RegistrationRAT               IMSServiceRAT
	SMSServiceKnown               bool
	SMSService                    IMSServiceStatus
	SMSRATKnown                   bool
	SMSRAT                        IMSServiceRAT
	VoIPServiceKnown              bool
	VoIPService                   IMSServiceStatus
	VoIPRATKnown                  bool
	VoIPRAT                       IMSServiceRAT
	VTServiceKnown                bool
	VTService                     IMSServiceStatus
	VTRATKnown                    bool
	VTRAT                         IMSServiceRAT
	UTServiceKnown                bool
	UTService                     IMSServiceStatus
	UTRATKnown                    bool
	UTRAT                         IMSServiceRAT
	VSServiceKnown                bool
	VSService                     IMSServiceStatus
	VSRATKnown                    bool
	VSRAT                         IMSServiceRAT
}

// IMSRegistered reports whether the modem is registered on IMS.
func (s IMSAStatus) IMSRegistered() bool {
	return s.RegistrationKnown && s.Registration == IMSRegistrationStatusRegistered
}

// VoLTERegistered reports whether IMS VoIP service is registered over WWAN.
func (s IMSAStatus) VoLTERegistered() bool {
	return s.IMSRegistered() &&
		s.VoIPServiceKnown && s.VoIPService == IMSServiceStatusFullService &&
		s.VoIPRATKnown && s.VoIPRAT == IMSServiceRATWWAN
}
