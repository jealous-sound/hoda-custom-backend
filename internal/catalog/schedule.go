package catalog

import "time"

const (
	secondsPerDay              = 24 * 60 * 60
	NexusRotationVisibleEvents = 3
	permanentSaleWindow        = 0
)

func (o Offer) Free() bool {
	return o.Currency != CurrencyVoucher && o.Price == 0
}

func monthDay(date time.Time) int {
	return int(date.Month())*100 + date.Day()
}

func (c *Catalog) rotationPeriod(now time.Time) int64 {
	return now.Unix() / (int64(c.RotationDays) * secondsPerDay)
}

func (c *Catalog) PackOnSale(pack *Pack, now time.Time) bool {
	if pack.Rotation != nil {
		if c.RotationDays <= 0 || pack.Rotation.Count <= 0 {
			return false
		}
		return int(c.rotationPeriod(now)%int64(pack.Rotation.Count)) == pack.Rotation.Index
	}
	if pack.Schedule == nil {
		return true
	}
	today := monthDay(now.UTC())
	start, end := pack.Schedule.StartMonthDay, pack.Schedule.EndMonthDay
	if start > end {
		return today >= start || today <= end
	}
	return today >= start && today <= end
}

func (c *Catalog) NexusRotationShows(event int, now time.Time) bool {
	shown := &c.Nexus[event]
	if !shown.Rotates() || shown.Duration <= 0 {
		return true
	}
	pool, position := int64(0), int64(0)
	for index := range c.Nexus {
		if !c.Nexus[index].Rotates() {
			continue
		}
		if index == event {
			position = pool
		}
		pool++
	}
	offset := now.Unix() / int64(shown.Duration/time.Second) * NexusRotationVisibleEvents % pool
	return (position-offset+pool)%pool < NexusRotationVisibleEvents
}

func (c *Catalog) SaleWindow(pack *Pack, now time.Time) int64 {
	if pack.Rotation != nil && c.RotationDays > 0 {
		return c.rotationPeriod(now)
	}
	if pack.Schedule == nil {
		return permanentSaleWindow
	}
	date := now.UTC()
	year := int64(date.Year())
	saleBeganLastYear := pack.Schedule.StartMonthDay > pack.Schedule.EndMonthDay &&
		monthDay(date) <= pack.Schedule.EndMonthDay
	if saleBeganLastYear {
		return year - 1
	}
	return year
}
