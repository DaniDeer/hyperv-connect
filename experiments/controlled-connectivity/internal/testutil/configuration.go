// Package testutil provides shared test fixtures.
package testutil

// HostConfiguration is a valid declarative test configuration.
const HostConfiguration = `
version: 1

connections:
  virtualMachines:
    - id: "11111111-1111-1111-1111-111111111111"
      policy: developer

    - id: "22222222-2222-2222-2222-222222222222"
      policy: restricted

policies:
  developer:
    tcp:
      default: allow
    udp:
      default: deny

  restricted:
    tcp:
      default: deny
      rules:
        - action: allow
          destination: 192.0.2.0/24
          ports: [443]
    udp:
      default: deny
`
