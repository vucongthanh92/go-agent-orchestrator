package task

type Approval struct {
	Kind            string `json:"kind"`
	Decision        string `json:"decision"`
	ExpectedVersion int64  `json:"expected_state_version"`
	PlanDigest      string `json:"plan_digest"`
	TestsDigest     string `json:"tests_digest"`
	PolicyDigest    string `json:"policy_digest"`
	BaseSHA         string `json:"base_sha"`
	CandidateSHA    string `json:"candidate_sha"`
}
