package vorbis

import "math"

type bitrateState struct {
	managed         bool
	avgReservoir    int
	minmaxReservoir int
	avgBitsper      int
	minBitsper      int
	maxBitsper      int
	shortPerLong    int
	avgfloat        float64
	choice          int
}

func newBitrateState(c *encSetup) bitrateState {
	var bm bitrateState

	bi := &c.bi
	if bi.reservoirBits <= 0 {
		return bm
	}

	rate := float64(c.rate)
	half := float64(c.blocksizes[0] >> 1)

	bm.shortPerLong = c.blocksizes[1] / c.blocksizes[0]
	bm.managed = true
	bm.avgBitsper = rint(1. * float64(bi.avgRate) * half / rate)
	bm.minBitsper = rint(1. * float64(bi.minRate) * half / rate)
	bm.maxBitsper = rint(1. * float64(bi.maxRate) * half / rate)
	bm.avgfloat = packetBlobs / 2

	fill := int(float64(bi.reservoirBits) * bi.reservoirBias)
	bm.minmaxReservoir = fill
	bm.avgReservoir = fill

	return bm
}

func (bm *bitrateState) addBlock(c *encSetup, blobs []bitWriter, w int) int {
	bi := &c.bi
	choice := rint(bm.avgfloat)
	thisBits := len(blobs[choice].bytes()) * 8

	minTarget, maxTarget := bm.minBitsper, bm.maxBitsper
	if w != 0 {
		minTarget *= bm.shortPerLong
		maxTarget *= bm.shortPerLong
	}

	samples := c.blocksizes[w] >> 1
	fill := int(float64(bi.reservoirBits) * bi.reservoirBias)

	if bm.avgBitsper > 0 {
		avgTarget := bm.avgBitsper
		if w != 0 {
			avgTarget *= bm.shortPerLong
		}

		slewlimit := 15. / bi.slewDamp

		if bm.avgReservoir+(thisBits-avgTarget) > fill {
			for choice > 0 && thisBits > avgTarget && bm.avgReservoir+(thisBits-avgTarget) > fill {
				choice--
				thisBits = len(blobs[choice].bytes()) * 8
			}
		} else if bm.avgReservoir+(thisBits-avgTarget) < fill {
			for choice+1 < packetBlobs && thisBits < avgTarget && bm.avgReservoir+(thisBits-avgTarget) < fill {
				choice++
				thisBits = len(blobs[choice].bytes()) * 8
			}
		}

		slew := math.RoundToEven(float64(choice)-bm.avgfloat) / float64(samples) * float64(c.rate)
		slew = min(max(slew, -slewlimit), slewlimit)
		bm.avgfloat += float64(slew / float64(c.rate) * float64(samples))
		choice = rint(bm.avgfloat)
		thisBits = len(blobs[choice].bytes()) * 8
	}

	if bm.minBitsper > 0 && thisBits < minTarget {
		for bm.minmaxReservoir-(minTarget-thisBits) < 0 {
			choice++
			if choice >= packetBlobs {
				break
			}

			thisBits = len(blobs[choice].bytes()) * 8
		}
	}

	if bm.maxBitsper > 0 && thisBits > maxTarget {
		for bm.minmaxReservoir+(thisBits-maxTarget) > bi.reservoirBits {
			choice--
			if choice < 0 {
				break
			}

			thisBits = len(blobs[choice].bytes()) * 8
		}
	}

	if choice < 0 {
		maxsize := (maxTarget + (bi.reservoirBits - bm.minmaxReservoir)) / 8
		choice = 0
		bm.choice = 0

		if len(blobs[0].bytes()) > maxsize {
			blobs[0].truncate(maxsize * 8)
			thisBits = len(blobs[0].bytes()) * 8
		}
	} else {
		minsize := (minTarget - bm.minmaxReservoir + 7) / 8
		choice = min(choice, packetBlobs-1)
		bm.choice = choice

		minsize -= len(blobs[choice].bytes())
		for ; minsize > 0; minsize-- {
			blobs[choice].write(0, 8)
		}

		thisBits = len(blobs[choice].bytes()) * 8
	}

	if bm.minBitsper > 0 || bm.maxBitsper > 0 {
		switch {
		case maxTarget > 0 && thisBits > maxTarget:
			bm.minmaxReservoir += thisBits - maxTarget
		case minTarget > 0 && thisBits < minTarget:
			bm.minmaxReservoir += thisBits - minTarget
		case bm.minmaxReservoir > fill:
			if maxTarget > 0 {
				bm.minmaxReservoir += thisBits - maxTarget
				bm.minmaxReservoir = max(bm.minmaxReservoir, fill)
			} else {
				bm.minmaxReservoir = fill
			}
		default:
			if minTarget > 0 {
				bm.minmaxReservoir += thisBits - minTarget
				bm.minmaxReservoir = min(bm.minmaxReservoir, fill)
			} else {
				bm.minmaxReservoir = fill
			}
		}
	}

	if bm.avgBitsper > 0 {
		avgTarget := bm.avgBitsper
		if w != 0 {
			avgTarget *= bm.shortPerLong
		}

		bm.avgReservoir += thisBits - avgTarget
	}

	return bm.choice
}
