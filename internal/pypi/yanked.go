package pypi

// yanked is whether a file was yanked, as the Simple Index says it.
type yanked bool

// UnmarshalJSON sets y to what readYanked reads.
func (y *yanked) UnmarshalJSON(data []byte) error {
	b, err := readYanked(data)
	if err != nil {
		return err
	}
	*y = yanked(b)
	return nil
}
