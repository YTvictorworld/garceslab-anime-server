// Package parking is what every parked feature shares (internal/parked/<feature>, see
// docs/architecture/overview.md, "Parking a feature"): the error a switched-off implementation
// returns and the answer its HTTP routes give. It holds no business rules and knows no feature.
package parking
