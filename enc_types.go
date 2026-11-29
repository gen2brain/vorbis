package vorbis

type att3 struct {
	att          [3]int
	boost, decay float32
}

type noiseguard struct {
	lo, hi, fixed int
}

type adjStereo struct {
	pre, post       [15]int
	kHz, lowpasskHz [15]float32
}

type psyGlobal struct {
	eighthOctaveLines    int
	preechoThresh        [12]float32
	postechoThresh       [12]float32
	stretchPenalty       float32
	preechoMinenergy     float32
	ampmaxAttPerSec      float32
	couplingPkHz         [15]int
	couplingPointlimit   [2][15]int
	couplingPrepointamp  [15]int
	couplingPostpointamp [15]int
	slidingLowpass       [2][15]int
}

type floor1Template struct {
	partitions                                           int
	partitionClass                                       [31]int
	classDim, classSubs, classBook                       [16]int
	classSubbook                                         [16][8]int
	mult                                                 int
	postlist                                             [65]int
	maxover, maxunder, maxerr, twofitweight, twofitatten float32
	n                                                    int
}

type residueTemplateInfo struct {
	begin, end, grouping, partitions, partvals, groupbook int
	secondstages                                          [64]int
	classmetric1, classmetric2                            [64]int
}

type residueTemplate struct {
	resType, limitType, grouping int
	res                          *residueTemplateInfo
	bookAux, bookAuxManaged      *staticBook
	booksBase, booksBaseManaged  *[12][4]*staticBook
}

type mappingTemplate struct {
	maps [2]mapping
	res  []residueTemplate
}

type vorbisInfoPsy struct {
	blockflag        int
	athAdjatt        float32
	athMaxatt        float32
	toneMasteratt    [3]float32
	toneCenterboost  float32
	toneDecay        float32
	toneAbsLimit     float32
	toneatt          [17]float32
	noisemaskp       int
	noisemaxsupp     float32
	noisewindowlo    float32
	noisewindowhi    float32
	noisewindowlomin int
	noisewindowhimin int
	noisewindowfixed int
	noiseoff         [3][17]float32
	noisecompand     [40]float32
	noisecompandHigh [40]float32
	flacint          float32
	maxCurveDB       float32
	normalP          int
	normalStart      int
	normalPartition  int
	normalThresh     float64
}

type setupTemplate struct {
	mappings                 int
	rateMapping              []float64
	qualityMapping           []float64
	preAmp                   []float32
	couplingRestriction      int
	samplerateMin            int
	samplerateMax            int
	blocksizeShort           []int
	blocksizeLong            []int
	toneMasteratt            []att3
	tone0dB                  []int
	toneDBsuppress           []int
	toneAdjImpulse           [][17]int
	toneAdjLong              [][17]int
	toneAdjOther             [][17]int
	noiseguards              []noiseguard
	noiseBiasImpulse         [][3][17]int
	noiseBiasPadding         [][3][17]int
	noiseBiasTrans           [][3][17]int
	noiseBiasLong            [][3][17]int
	noiseDBsuppress          []int
	noiseCompand             [][40]int
	noiseCompandShortMapping []float64
	noiseCompandLongMapping  []float64
	noiseNormalStart         [2][]int
	noiseNormalPartition     [2][]int
	noiseNormalThresh        []float64
	athFloat                 []int
	athAbs                   []int
	lowpass                  []float64
	globalParams             []psyGlobal
	globalMapping            []float64
	stereoModes              []adjStereo
	floorBooks               [][]*staticBook
	floorParams              []floor1Template
	floorMappings            int
	floorMappingList         [][]int
	maps                     []mappingTemplate
}

type aotuvPreset struct {
	tonecompEndp  int
	tonecompThres float32
	minNNLp       int
	tonefixEnd    int
}
