//go:build android

package nics

type adapterInfo struct {
	v4, v6  bool
	virtual string
	desc    string
}

func adapterInfos() (map[int]adapterInfo, error) {
	return nil, nil
}
