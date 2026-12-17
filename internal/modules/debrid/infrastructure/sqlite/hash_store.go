package sqlite

// HashStore implements premiumize.HashStore on top of the app database, so transfer hashes
// survive a restart instead of only living in the provider's in-memory cache. (It was
// premiumizeHashStore in internal/debrid/client until refactor step S-13.)
type HashStore struct {
	hashes   *TransferHashes
	provider string
}

// NewHashStore keeps the transfer hashes of provider ("premiumize") in hashes.
func NewHashStore(hashes *TransferHashes, provider string) *HashStore {
	return &HashStore{hashes: hashes, provider: provider}
}

func (s *HashStore) LoadAll() (map[string]string, error) {
	rows, err := s.hashes.GetDebridTransferHashes(s.provider)
	if err != nil {
		return nil, err
	}

	ret := make(map[string]string, len(rows))
	for _, row := range rows {
		ret[row.TransferID] = row.Hash
	}

	return ret, nil
}

func (s *HashStore) Save(transferId, hash string) {
	_ = s.hashes.UpsertDebridTransferHash(s.provider, transferId, hash)
}

func (s *HashStore) Delete(transferId string) {
	_ = s.hashes.DeleteDebridTransferHash(s.provider, transferId)
}
