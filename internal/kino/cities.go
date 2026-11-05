package kino

import (
	"math"
	"strings"
)

// City is a kino.kz city. IDs are kino.kz's own (the "city" cookie value);
// the list and coordinates come from kino.kz's website bundle (Nov 2026).
type City struct {
	ID       int
	Name     string // Russian
	NameEN   string
	Lat, Lon float64
}

var Cities = []City{
	{1, "Астана", "Astana", 51.143969, 71.435801},
	{2, "Алматы", "Almaty", 43.238293, 76.945465},
	{18, "Шымкент", "Shymkent", 42.315514, 69.586907},
	{7, "Караганда", "Karaganda", 49.807754, 73.088504},
	{4, "Актобе", "Aktobe", 50.300371, 57.154555},
	{14, "Тараз", "Taraz", 42.901183, 71.378309},
	{10, "Павлодар", "Pavlodar", 52.285577, 76.940947},
	{17, "Усть-Каменогорск", "Oskemen", 49.948759, 82.628459},
	{12, "Семей", "Semey", 50.416526, 80.25617},
	{5, "Атырау", "Atyrau", 47.106615, 51.91338},
	{8, "Костанай", "Kostanay", 53.21448, 63.632073},
	{9, "Кызылорда", "Kyzylorda", 44.842557, 65.502545},
	{16, "Уральск", "Oral", 51.20398, 51.370375},
	{11, "Петропавловск", "Petropavlovsk", 54.865472, 69.135602},
	{3, "Актау", "Aktau", 43.635379, 51.169135},
	{15, "Темиртау", "Temirtau", 50.058756, 72.953424},
	{47, "Туркестан", "Turkestan", 43.301986, 68.270345},
	{13, "Талдыкорган", "Taldykorgan", 45.017837, 78.382096},
	{20, "Кокшетау", "Kokshetau", 53.284635, 69.377527},
	{19, "Экибастуз", "Ekibastuz", 51.729692, 75.32662},
	{28, "Рудный", "Rudnyi", 52.964432, 63.133392},
	{23, "Жанаозен", "Zhanaozen", 43.343266, 52.865792},
	{40, "Жезказган", "Zhezkazgan", 47.79025, 67.710714},
	{6, "Балхаш", "Balkhash", 46.839326, 74.983356},
	{90, "Конаев", "Konaev", 43.875322, 77.058954},
	{98, "Косшы", "Qosshy", 50.9758156, 71.349587},
	{99, "Каскелен", "Kaskelen", 43.202452, 76.622282},
	{49, "Талгар", "Talgar", 43.304539, 77.239658},
	{89, "Степногорск", "Stepnogorsk", 52.35183, 71.88528},
	{22, "Щучинск", "Shchuchinsk", 52.942107, 70.210131},
	{88, "Риддер", "Ridder", 50.33886, 83.506329},
	{95, "Сатпаев", "Satpayev", 47.8967, 67.5333},
	{92, "Аксай", "Aksay", 51.150969, 53.022068},
	{96, "Шиели", "Shieli", 44.167573, 66.736893},
	{97, "Бейнеу", "Beyneu", 45.290995, 55.178756},
	{93, "Жетысай", "Zhetysai", 40.771418, 68.329987},
	{94, "Житикара", "Jitiqara", 52.183929, 61.189832},
	{100, "Агадырь", "Agadyr", 48.255985, 72.85158},
	{133, "Байконур", "Baikonur", 45.617461, 63.321801},
	{134, "Шетпе", "Shetpe", 44.137924, 52.162406},
	{135, "Узынагаш", "Uzynagash", 43.219326, 76.317062},
	{136, "Есик", "Esik", 43.349782, 77.458713},
	{137, "Хромтау", "Khromtau", 50.254355, 58.430636},
	{138, "Кульсары", "Kulsary", 46.950273, 54.014525},
	{139, "Жаркент", "Zharkent", 44.183355, 80.00088},
	{140, "Сарыагаш", "Saryagash", 41.45142, 69.167232},
	{141, "Шу", "Shu", 43.611782, 73.760237},
	{142, "Коргалжын", "Korgalzhyn", 50.59235, 70.021507},
	{143, "Аягоз", "Ayagoz", 47.949862, 80.431536},
	{176, "Жанакорган", "Zhanakorgan", 43.903274, 67.269127},
	{177, "Кентау", "Kentau", 43.502599, 68.497609},
	{178, "Казалы", "Kazaly", 45.766522, 62.102191},
	{179, "Аральск", "Aral", 46.813421, 61.669605},
	{180, "Шалкар", "Shalkar", 47.812998, 59.613339},
	{181, "Кандыагаш", "Kandyagash", 49.469159, 57.385135},
	{182, "Шынгырлау", "Shyngyrlau", 51.096197, 54.085152},
	{183, "Каратобе", "Karatobe", 49.691063, 53.507777},
	{184, "Жымпиты", "Zhympity", 50.255043, 52.601292},
	{185, "Индер", "Inder", 48.555399, 51.744932},
	{186, "Курмангазы", "Kurmangazy", 46.604301, 49.27302},
	{187, "Макат", "Makat", 47.647957, 53.318381},
	{188, "Жанаарка", "Zhanaarka", 48.688529, 71.651221},
	{189, "Каркаралы", "Karkaraly", 49.410305, 75.478992},
	{190, "Зайсан", "Zaysan", 47.46219, 84.873767},
	{191, "Маканшы", "Makanshy", 46.784264, 82.019676},
	{192, "Ушарал", "Usharal", 46.162364, 80.944104},
	{193, "Тюлькубас", "Tulkibas", 42.486064, 70.286425},
	{194, "Чапай", "Chapay", 50.191835, 51.166767},
	{195, "Жанакала", "Zhanakala", 49.221301, 50.290726},
	{196, "Аркалык", "Arkalyk", 50.26107, 66.889476},
	{197, "Текели", "Tekeli", 44.8601, 78.7629},
	{199, "Караганда-Сортировочная", "Karaganda-Sortirovochnaya", 49.968006, 73.226685},
	{200, "Каражал", "Karazhal", 48.006218, 70.813808},
	{201, "Жайрем", "Zhairem", 48.30463, 70.199782},
	{202, "Приозёрск", "Priozersk", 46.032664, 73.689103},
	{83, "Алаколь", "Alakol", 0, 0}, // no coordinates on kino.kz
}

// aliases maps other spellings people actually type to city IDs.
var aliases = map[string]int{
	"нур-султан": 1, "нурсултан": 1, "астане": 1, "астаны": 1, "акмола": 1, "целиноград": 1,
	"алмата": 2, "алма-ата": 2, "алмате": 2, "алматы": 2,
	"шым": 18, "чимкент": 18, "шымкенте": 18,
	"караганды": 7, "қарағанды": 7, "караганде": 7,
	"актюбинск": 4, "ақтөбе": 4,
	"өскемен": 17, "оскемен": 17, "усть-каменогорске": 17, "уке": 17,
	"семипалатинск": 12,
	"орал":          16, "уральске": 16,
	"қостанай": 8, "кустанай": 8,
	"қызылорда": 9,
	"петропавл": 11, "петропавловске": 11,
	"капчагай": 90, "қонаев": 90,
	"туркистан": 47, "түркістан": 47,
	"талдыкоргане": 13,
}

// CityByID returns the city with the given kino.kz id.
func CityByID(id int) (City, bool) {
	for _, c := range Cities {
		if c.ID == id {
			return c, true
		}
	}
	return City{}, false
}

// FindCity resolves a city name typed by a human ("алматы", "Almaty", "Шымкенте").
func FindCity(name string) (City, bool) {
	q := strings.ToLower(strings.TrimSpace(name))
	q = strings.TrimPrefix(q, "г. ")
	q = strings.TrimPrefix(q, "город ")
	if q == "" {
		return City{}, false
	}
	if id, ok := aliases[q]; ok {
		return CityByID(id)
	}
	for _, c := range Cities {
		if strings.ToLower(c.Name) == q || strings.ToLower(c.NameEN) == q {
			return c, true
		}
	}
	// Russian case endings: "в Караганде", "из Актобе" — match by stem.
	for _, c := range Cities {
		stem := []rune(strings.ToLower(c.Name))
		if len(stem) > 5 && strings.HasPrefix(q, string(stem[:len(stem)-1])) {
			return c, true
		}
	}
	return City{}, false
}

// NearestCity returns the kino.kz city closest to the coordinates and the
// distance in km. Points more than maxKm away from any city return ok=false.
func NearestCity(lat, lon, maxKm float64) (City, float64, bool) {
	best, bestKm := City{}, math.MaxFloat64
	for _, c := range Cities {
		if c.Lat == 0 && c.Lon == 0 {
			continue
		}
		if d := haversineKm(lat, lon, c.Lat, c.Lon); d < bestKm {
			best, bestKm = c, d
		}
	}
	return best, bestKm, bestKm <= maxKm
}

func haversineKm(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371.0
	rad := math.Pi / 180
	dLat, dLon := (lat2-lat1)*rad, (lon2-lon1)*rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * r * math.Asin(math.Sqrt(a))
}
