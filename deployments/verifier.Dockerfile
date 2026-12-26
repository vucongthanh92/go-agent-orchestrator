FROM golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS warm
RUN mkdir -p /tmp/gao-warm /opt/gao-cache && \
    printf 'module example.com/credit\n\ngo 1.27.5\n' > /tmp/gao-warm/go.mod && \
    printf 'package credit\nfunc Total(ids []string) int { return len(ids) }\n' > /tmp/gao-warm/credit.go && \
    printf 'package credit\nimport "testing"\nfunc TestWarm(t *testing.T) { if Total(nil)!=0 { t.Fatal("warm") } }\n' > /tmp/gao-warm/credit_test.go && \
    cd /tmp/gao-warm && \
    GOCACHE=/opt/gao-cache GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off go test -count=1 . && \
    GOCACHE=/opt/gao-cache GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off go test -race -count=1 . && \
    GOCACHE=/opt/gao-cache GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off go vet . && \
    du -sh /opt/gao-cache && rm -rf /tmp/gao-warm

# Copy the trusted root filesystem, not its inherited environment/configuration.
# The workload receives only PATH/HOME/TMPDIR from RunnerManager, no credentials.
FROM scratch
COPY --from=warm / /
ENV PATH=/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin
